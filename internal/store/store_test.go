package store

import (
	"fmt"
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
