package store

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"mycompare/internal/rules"
)

func TestSaveAndOpen(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	if len(s.Data.Session.Tabs) != 0 {
		t.Fatalf("a fresh store has no session")
	}
	s.Data.Session = State{
		Tabs: []TabState{
			{Kind: "text", Left: "a.go", Right: "b.go", Rules: rules.Rules{IgnoreSpace: true}},
			{Kind: "folder", Left: "/l", Right: "/r", ModeIndex: 2, Tolerance: 5},
		},
		Tab: 2,
	}
	s.AddRecent(Recent{Kind: "text", Left: "a.go", Right: "b.go"})
	s.SaveRuleSet(RuleSet{Name: "宽松", Rules: rules.Rules{IgnoreSpace: true, IgnoreCase: true}})
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}

	s2 := Open(dir)
	if len(s2.Data.Session.Tabs) != 2 || s2.Data.Session.Tab != 2 {
		t.Fatalf("got %+v", s2.Data.Session)
	}
	if !s2.Data.Session.Tabs[0].Rules.IgnoreSpace {
		t.Error("rules did not round-trip")
	}
	if len(s2.Data.Recents) != 1 || s2.Data.Recents[0].Left != "a.go" {
		t.Errorf("recents = %+v", s2.Data.Recents)
	}
	if len(s2.Data.RuleSets) != 1 || s2.Data.RuleSets[0].Name != "宽松" {
		t.Errorf("rule sets = %+v", s2.Data.RuleSets)
	}
}

func TestAddRecentDedupesAndCaps(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "nested")) // a directory that does not exist yet
	for i := 0; i < 5; i++ {
		s.AddRecent(Recent{Kind: "text", Left: "a.go", Right: "b.go"})
	}
	if len(s.Data.Recents) != 1 {
		t.Fatalf("repeated opens of the same pair should collapse to one entry, got %d", len(s.Data.Recents))
	}

	s2 := Open(t.TempDir())
	for i := 0; i < MaxRecents+5; i++ {
		s2.AddRecent(Recent{Kind: "text", Left: fmt.Sprintf("f%d.go", i)})
	}
	if len(s2.Data.Recents) != MaxRecents {
		t.Errorf("got %d recents, want %d", len(s2.Data.Recents), MaxRecents)
	}
	if s2.Data.Recents[0].Left != fmt.Sprintf("f%d.go", MaxRecents+4) {
		t.Errorf("the most recent entry should be first: %+v", s2.Data.Recents[0])
	}
}

func TestRuleSetReplaceAndDelete(t *testing.T) {
	s := Open(t.TempDir())
	s.SaveRuleSet(RuleSet{Name: "a", Rules: rules.Rules{IgnoreSpace: true}})
	s.SaveRuleSet(RuleSet{Name: "a", Rules: rules.Rules{IgnoreCase: true}})
	if len(s.Data.RuleSets) != 1 || s.Data.RuleSets[0].Rules.IgnoreSpace {
		t.Fatalf("saving the same name should replace it: %+v", s.Data.RuleSets)
	}
	s.SaveRuleSet(RuleSet{Name: "b"})
	s.DeleteRuleSet("a")
	if len(s.Data.RuleSets) != 1 || s.Data.RuleSets[0].Name != "b" {
		t.Fatalf("got %+v", s.Data.RuleSets)
	}
}

func TestLabel(t *testing.T) {
	r := Recent{Kind: "merge", Left: "/p/l.txt", Base: "/p/b.txt", Right: "/p/r.txt"}
	if got, want := r.Label(), "l.txt / b.txt / r.txt"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	r2 := Recent{Kind: "text", Left: "/p/l.txt", Right: ""}
	if got, want := r2.Label(), "l.txt ↔ ？"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestOpenCorruptFileRenamesAndStartsEmpty is the regression for a
// day-one bug: a store file that fails to parse (half-written by a
// crash, or from a future version) used to be silently treated as
// empty, and the first Save afterwards would overwrite it for good —
// losing every open tab, the whole recent list and every named rule
// set with no prompt and no way back. Open must instead rename the
// unreadable file aside before starting fresh, so it is not lost and
// is not in Save's way either.
func TestOpenCorruptFileRenamesAndStartsEmpty(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mycompare.json")
	bad := []byte(`{"session": {"tabs": [`) // truncated, invalid JSON
	if err := os.WriteFile(path, bad, 0o644); err != nil {
		t.Fatal(err)
	}

	s := Open(dir)

	if len(s.Data.Session.Tabs) != 0 || len(s.Data.Recents) != 0 || len(s.Data.RuleSets) != 0 {
		t.Fatalf("a corrupt file must start Data empty, got %+v", s.Data)
	}
	if s.CorruptBackup == "" {
		t.Fatal("CorruptBackup was not set")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the original path should have been renamed away, got err=%v", err)
	}
	got, err := os.ReadFile(s.CorruptBackup)
	if err != nil {
		t.Fatalf("backup file not found at %q: %v", s.CorruptBackup, err)
	}
	if string(got) != string(bad) {
		t.Errorf("backup content = %q, want the original %q", got, bad)
	}

	// Save must not touch the backup: it only (re)creates path.
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	got2, err := os.ReadFile(s.CorruptBackup)
	if err != nil || string(got2) != string(bad) {
		t.Errorf("Save must not alter the backup; got %q, err=%v", got2, err)
	}
}

// TestOpenMissingFileHasNoBackup confirms the ordinary first-run case
// (no file yet) is unaffected: no backup, no corrupt-file error.
func TestOpenMissingFileHasNoBackup(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "never-created"))
	if s.CorruptBackup != "" {
		t.Errorf("CorruptBackup = %q, want empty for a store that never existed", s.CorruptBackup)
	}
}

// TestAddRecentKeepsMergesWithDifferentOut is the regression for a
// dedup bug: two merges with the same left/right/base but different
// output paths used to collapse into one entry (Out was not part of
// the comparison), silently dropping the other merge from the list.
func TestAddRecentKeepsMergesWithDifferentOut(t *testing.T) {
	s := Open(t.TempDir())
	s.AddRecent(Recent{Kind: "merge", Left: "l", Right: "r", Base: "b", Out: "out1"})
	s.AddRecent(Recent{Kind: "merge", Left: "l", Right: "r", Base: "b", Out: "out2"})
	if len(s.Data.Recents) != 2 {
		t.Fatalf("two merges differing only in Out should both be kept, got %+v", s.Data.Recents)
	}
	// Re-adding the same Out as an existing entry still dedupes it.
	s.AddRecent(Recent{Kind: "merge", Left: "l", Right: "r", Base: "b", Out: "out1"})
	if len(s.Data.Recents) != 2 {
		t.Fatalf("re-adding the same Out should still dedupe, got %+v", s.Data.Recents)
	}
}
