package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mycompare/internal/store"
)

// TestTextSessionStateRoundTripsViewSettings is the regression for a
// gap the ponytail audit found: a text session's layout, split
// position, word wrap, "show all lines" and inline-highlight mode used
// to be dropped on save, so every restored tab came back in newDiff's
// plain defaults regardless of how the user had left it.
func TestTextSessionStateRoundTripsViewSettings(t *testing.T) {
	a := newApp(false)
	s := newTextSession(a, "examples/text/left.go", "examples/text/right.go")
	s.layout.Set(int(editor.DiffUnified))
	d := s.diff.Peek()
	d.SplitPercent = 35
	s.wrap.Set(true)
	s.expandUnchanged.Set(true)
	s.inline.Set(inlineModes[3]) // "按字符"

	saved := s.State()
	if saved.Layout != int(editor.DiffUnified) || saved.SplitPercent != 35 ||
		!saved.Wrap || !saved.ExpandUnchanged || saved.Inline != inlineModes[3] {
		t.Fatalf("State() did not carry the view settings: %+v", saved)
	}

	s2 := newTextSessionFromState(a, saved)
	if s2.layout.Peek() != int(editor.DiffUnified) {
		t.Errorf("Layout = %v, want %v", s2.layout.Peek(), editor.DiffUnified)
	}
	if s2.diff.Peek().SplitPercent != 35 {
		t.Errorf("SplitPercent = %v, want 35", s2.diff.Peek().SplitPercent)
	}
	if !s2.wrap.Peek() {
		t.Error("Wrap did not restore")
	}
	if !s2.expandUnchanged.Peek() {
		t.Error("ExpandUnchanged did not restore")
	}
	if s2.inline.Peek() != inlineModes[3] {
		t.Errorf("inline = %q, want %q", s2.inline.Peek(), inlineModes[3])
	}
}

// TestTextSessionStateDefaultsWhenUnset confirms a tab saved before
// this field existed (a zero-value TabState) restores to exactly the
// same defaults newTextSession itself would give a brand new tab —
// no behavior change for old saved files.
func TestTextSessionStateDefaultsWhenUnset(t *testing.T) {
	a := newApp(false)
	fresh := newTextSession(a, "", "")
	restored := newTextSessionFromState(a, store.TabState{Kind: "text"})

	if restored.layout.Peek() != fresh.layout.Peek() {
		t.Errorf("Layout = %v, want default %v", restored.layout.Peek(), fresh.layout.Peek())
	}
	if restored.wrap.Peek() != fresh.wrap.Peek() {
		t.Errorf("Wrap = %v, want default %v", restored.wrap.Peek(), fresh.wrap.Peek())
	}
	if restored.inline.Peek() != fresh.inline.Peek() {
		t.Errorf("inline = %q, want default %q", restored.inline.Peek(), fresh.inline.Peek())
	}
}

// TestFolderSessionStateRoundTripsViewSettings covers the matching gap
// for folder sessions: the file-name search box, status filter and
// column sort used to be lost on restore.
func TestFolderSessionStateRoundTripsViewSettings(t *testing.T) {
	a := newApp(false)
	s := newFolderSession(a, "examples/folders/left", "examples/folders/right")
	s.search.Set("readme")
	s.filter.Set(1) // "差异"
	s.sort.Set(ui.SortOrder{Column: "name", Descending: true})

	saved := s.State()
	if saved.Search != "readme" || saved.FilterIndex != 1 ||
		saved.SortColumn != "name" || !saved.SortDescending {
		t.Fatalf("State() did not carry the list settings: %+v", saved)
	}

	s2 := newFolderSessionFromState(a, saved)
	if s2.search.Peek() != "readme" {
		t.Errorf("search = %q, want %q", s2.search.Peek(), "readme")
	}
	if s2.filter.Peek() != 1 {
		t.Errorf("filter = %d, want 1", s2.filter.Peek())
	}
	sort := s2.sort.Peek()
	if sort.Column != "name" || !sort.Descending {
		t.Errorf("sort = %+v, want {name true}", sort)
	}
}

// TestFolderSessionStateDefaultsWhenUnset mirrors the text case: an
// old saved tab with none of these fields must restore like a brand
// new one, not like one with an out-of-range or garbage filter index.
func TestFolderSessionStateDefaultsWhenUnset(t *testing.T) {
	a := newApp(false)
	restored := newFolderSessionFromState(a, store.TabState{Kind: "folder"})
	if restored.search.Peek() != "" {
		t.Errorf("search = %q, want empty", restored.search.Peek())
	}
	if restored.filter.Peek() != 0 {
		t.Errorf("filter = %d, want 0", restored.filter.Peek())
	}
	sort := restored.sort.Peek()
	if sort.Column != "" || sort.Descending {
		t.Errorf("sort = %+v, want zero value", sort)
	}
}

// TestFolderSessionStateIgnoresOutOfRangeFilterIndex guards the bounds
// check: a FilterIndex a future version drops, or a hand-edited file,
// must fall back to 0 rather than index out of filterNames.
func TestFolderSessionStateIgnoresOutOfRangeFilterIndex(t *testing.T) {
	a := newApp(false)
	restored := newFolderSessionFromState(a, store.TabState{Kind: "folder", FilterIndex: 999})
	if restored.filter.Peek() != 0 {
		t.Errorf("filter = %d, want 0 for an out-of-range saved index", restored.filter.Peek())
	}
}
