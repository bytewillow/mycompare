// Package store saves and loads the app's state across runs: which
// sessions were open, recently opened files and folders, and named rule
// sets, all as one JSON file in the user's application data directory.
package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"

	"mycompare/internal/rules"
)

// TabState is one open session, enough to reopen it the way it was.
type TabState struct {
	Kind  string `json:"kind"` // "text", "folder", "merge", "hex", "image", "table"
	Left  string `json:"left,omitempty"`
	Right string `json:"right,omitempty"`
	Base  string `json:"base,omitempty"` // merge
	Out   string `json:"out,omitempty"`  // merge
	// ModeIndex is folder's compareModes index: 0 quick, 1 size, 2
	// content. An index a future version drops falls back to 0.
	ModeIndex      int         `json:"mode,omitempty"`
	Exclude        string      `json:"exclude,omitempty"`
	Tolerance      float64     `json:"tolerance,omitempty"`
	Rules          rules.Rules `json:"rules,omitempty"`
	Filters        string      `json:"filters,omitempty"`
	Replace        string      `json:"replace,omitempty"`
	ReportAll      bool        `json:"reportAll,omitempty"`
	ExpandArchives bool        `json:"expandArchives,omitempty"`

	// Layout, SplitPercent, Wrap, ExpandUnchanged and Inline are
	// text's diff view, lost on restore before this field existed: an
	// old saved file without them falls back to newDiff's own
	// defaults (split layout, half split, no wrap, unchanged lines
	// collapsed, word-merged inline highlight), which is the same
	// zero-value behavior as a session that never had them.
	Layout          int     `json:"layout,omitempty"`
	SplitPercent    float32 `json:"splitPercent,omitempty"`
	Wrap            bool    `json:"wrap,omitempty"`
	ExpandUnchanged bool    `json:"expandUnchanged,omitempty"`
	Inline          string  `json:"inline,omitempty"`

	// Search, FilterIndex, SortColumn and SortDescending are folder's
	// list view: a restored folder session used to always come back
	// with an empty search, no filter and name order. Missing fields
	// fall back to the same defaults.
	Search         string `json:"search,omitempty"`
	FilterIndex    int    `json:"filterIndex,omitempty"`
	SortColumn     string `json:"sortColumn,omitempty"`
	SortDescending bool   `json:"sortDescending,omitempty"`
}

// State is a window's tabs, saved when the app quits and restored when it
// next starts with no files given on the command line.
type State struct {
	Tabs []TabState `json:"tabs,omitempty"`
	Tab  int        `json:"tab,omitempty"`
}

// RecentKind matches TabState.Kind, for the home page's recent list.
type Recent struct {
	Kind  string    `json:"kind"`
	Left  string    `json:"left,omitempty"`
	Right string    `json:"right,omitempty"`
	Base  string    `json:"base,omitempty"`
	Out   string    `json:"out,omitempty"`
	When  time.Time `json:"when"`
}

// Label names a recent entry for the home page, by what it compares.
func (r Recent) Label() string {
	name := func(p string) string {
		if p == "" {
			return "？"
		}
		return filepath.Base(p)
	}
	switch r.Kind {
	case "merge":
		return name(r.Left) + " / " + name(r.Base) + " / " + name(r.Right)
	default:
		return name(r.Left) + " ↔ " + name(r.Right)
	}
}

// MaxRecents is how many recent entries are kept.
const MaxRecents = 20

// RuleSet is a named, reusable set of comparison rules.
type RuleSet struct {
	Name    string      `json:"name"`
	Rules   rules.Rules `json:"rules"`
	Filters string      `json:"filters,omitempty"`
	Replace string      `json:"replace,omitempty"`
}

// Data is everything persisted: the current session, the recent list and
// the saved rule sets.
type Data struct {
	Session  State     `json:"session"`
	Recents  []Recent  `json:"recents,omitempty"`
	RuleSets []RuleSet `json:"ruleSets,omitempty"`
	// Appearance is a mygo.ThemeSource value: "system", "light" or "dark".
	Appearance string `json:"appearance,omitempty"`
	// NoRestore turns off restoring Session on the next run that
	// starts with no files given: the home page's "启动时恢复上次的
	// 标签页" checkbox, unchecked.
	NoRestore bool `json:"noRestore,omitempty"`
}

// Store reads and writes Data as one JSON file.
type Store struct {
	path string
	Data Data
	// CorruptBackup is set by Open when the store's file existed but
	// could not be parsed, to the path it was renamed to.
	CorruptBackup string
}

// Open reads the store's file under dir (the application data directory):
// an empty Data when the file does not exist yet. A file that exists but
// fails to parse (half-written by a crash, a disk error, a future
// version's incompatible format) is renamed aside to a dated
// ".corrupt-<timestamp>" backup before starting from empty data, rather
// than silently discarded: the first Save afterwards would otherwise
// overwrite it for good, taking every open tab, the whole recent list
// and every named rule set with it, with no prompt and no way back.
// CorruptBackup names that backup when one was made, so the caller can
// tell the user.
func Open(dir string) *Store {
	s := &Store{path: filepath.Join(dir, "mycompare.json")}
	b, err := os.ReadFile(s.path)
	if err != nil {
		return s
	}
	if err := json.Unmarshal(b, &s.Data); err != nil {
		backup := s.path + ".corrupt-" + time.Now().Format("20060102-150405")
		if err := os.Rename(s.path, backup); err == nil {
			s.CorruptBackup = backup
		}
		s.Data = Data{}
	}
	return s
}

// Path is the store's JSON file, for a message that names it.
func (s *Store) Path() string { return s.path }

// Save writes the store to its file, creating the directory if needed.
func (s *Store) Save() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.Data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// AddRecent puts r first in the recent list, removing an earlier entry
// for the same paths and trimming the list to MaxRecents.
func (s *Store) AddRecent(r Recent) {
	r.When = time.Now()
	out := make([]Recent, 0, len(s.Data.Recents)+1)
	out = append(out, r)
	for _, o := range s.Data.Recents {
		// Out counts too: two merges that differ only in where they
		// write their result are different entries, not duplicates —
		// without it, re-opening one used to silently drop the other
		// from the list.
		if o.Kind == r.Kind && o.Left == r.Left && o.Right == r.Right && o.Base == r.Base && o.Out == r.Out {
			continue
		}
		out = append(out, o)
	}
	if len(out) > MaxRecents {
		out = out[:MaxRecents]
	}
	s.Data.Recents = out
}

// SaveRuleSet adds rs, or replaces the rule set of the same name.
func (s *Store) SaveRuleSet(rs RuleSet) {
	for i, o := range s.Data.RuleSets {
		if o.Name == rs.Name {
			s.Data.RuleSets[i] = rs
			return
		}
	}
	s.Data.RuleSets = append(s.Data.RuleSets, rs)
	sort.Slice(s.Data.RuleSets, func(i, j int) bool { return s.Data.RuleSets[i].Name < s.Data.RuleSets[j].Name })
}

// DeleteRuleSet removes the rule set named name.
func (s *Store) DeleteRuleSet(name string) {
	out := s.Data.RuleSets[:0]
	for _, o := range s.Data.RuleSets {
		if o.Name != name {
			out = append(out, o)
		}
	}
	s.Data.RuleSets = out
}
