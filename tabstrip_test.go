package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"mycompare/internal/store"
)

// fakeSession is a minimal session for driving the tab strip headlessly
// without pulling in a real text/folder session's file I/O.
type fakeSession struct {
	title  string
	dirty  bool
	closed bool
}

func (f *fakeSession) Title() string         { return f.title }
func (f *fakeSession) View()                 { ui.Text(f.title) }
func (f *fakeSession) Dirty() bool           { return f.dirty }
func (f *fakeSession) Close()                { f.closed = true }
func (f *fakeSession) State() store.TabState { return store.TabState{} }

// TestTabCloseButtonClosesOnlyThatTab drives the real tab strip headlessly
// and clicks the close icon of the middle tab: the click must close that
// session and leave the app on the tab it lands on, without having first
// selected (switched to) the tab being closed — this is the behavior the
// user asked for ("close button on every tab") and the risk flagged while
// building it (a nested click wrongly also firing the tab-select button).
func TestTabCloseButtonClosesOnlyThatTab(t *testing.T) {
	a := newApp(false)
	a.tab.Set(1)
	s1 := &fakeSession{title: "Alpha"}
	s2 := &fakeSession{title: "Bravo"}
	s3 := &fakeSession{title: "Charlie"}
	a.sessions.Set([]session{s1, s2, s3})

	tt := ui.NewTester(func() { a.view() }, 1200, 800)
	tt.Frame()

	if a.tab.Peek() != 1 {
		t.Fatalf("tab = %d before any click, want 1 (Alpha selected)", a.tab.Peek())
	}

	// Find the close icon that is specifically beside "Bravo" (the
	// middle tab), by position: the accessibility tree lists elements
	// in the order they were built, so the close button right after
	// Bravo's label button is Bravo's own, not Alpha's or Charlie's.
	var bravoLabelX, closeX, closeY float32
	foundLabel, foundClose := false, false
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleGroup && info.Name == "Bravo" {
			bravoLabelX = info.Bounds.X
			foundLabel = true
			continue
		}
		if foundLabel && !foundClose && info.Role == ui.RoleGroup && info.Name == "关闭" && info.Bounds.X > bravoLabelX {
			closeX = info.Bounds.X + info.Bounds.W/2
			closeY = info.Bounds.Y + info.Bounds.H/2
			foundClose = true
		}
	}
	if !foundLabel || !foundClose {
		t.Fatalf("could not locate Bravo's label (%v) and its close icon (%v) in the accessibility tree", foundLabel, foundClose)
	}

	// Click exactly that icon while a different tab (Alpha) is
	// selected: closing Bravo must not first switch to it, and must
	// not touch Alpha or Charlie.
	tt.ClickAt(ui.Point{X: closeX, Y: closeY})
	tt.Frame()

	if s1.closed {
		t.Fatalf("clicking Bravo's close icon must not close Alpha")
	}
	if s3.closed {
		t.Fatalf("clicking Bravo's close icon must not close Charlie")
	}
	if !s2.closed {
		t.Fatalf("clicking Bravo's close icon must close Bravo")
	}
	if a.tab.Peek() != 1 {
		t.Fatalf("tab = %d after closing Bravo while Alpha was selected, want to stay on Alpha (1)", a.tab.Peek())
	}
	if len(a.sessions.Peek()) != 2 {
		t.Fatalf("expected 2 sessions left, got %d", len(a.sessions.Peek()))
	}
}

// TestTabStripSelectsOnLabelClick confirms the sibling label button still
// switches tabs normally (the close icon living beside it, not inside
// it, must not have broken ordinary tab switching).
func TestTabStripSelectsOnLabelClick(t *testing.T) {
	a := newApp(false)
	s1 := &fakeSession{title: "Alpha"}
	s2 := &fakeSession{title: "Bravo"}
	a.sessions.Set([]session{s1, s2})

	tt := ui.NewTester(func() { a.view() }, 1200, 800)
	tt.Frame()

	if err := tt.Click("Bravo"); err != nil {
		t.Fatalf("could not click the Bravo tab label: %v", err)
	}
	tt.Frame()

	if a.tab.Peek() != 2 {
		t.Fatalf("tab = %d after clicking Bravo's label, want 2", a.tab.Peek())
	}
	if s1.closed || s2.closed {
		t.Fatalf("clicking a tab label must not close any session")
	}
}
