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
	Kind  string `json:"kind"` // "text", "folder", "merge", "hex"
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
}

// Store reads and writes Data as one JSON file.
type Store struct {
	path string
	Data Data
}

// Open reads the store's file under dir (the application data directory),
// an empty Data when the file does not exist yet or cannot be read.
func Open(dir string) *Store {
	s := &Store{path: filepath.Join(dir, "mycompare.json")}
	if b, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(b, &s.Data)
	}
	return s
}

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
		if o.Kind == r.Kind && o.Left == r.Left && o.Right == r.Right && o.Base == r.Base {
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
