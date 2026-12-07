package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mycompare/internal/fileutil"
)

// newTestTextSession builds a bare textSession with the signals newDiff
// and openLineDetail/applyLineDetail need, without the file-loading
// machinery reload() would otherwise run.
func newTestTextSession() *textSession {
	return &textSession{
		app:             newApp(false),
		leftPath:        ui.NewSignal(""),
		rightPath:       ui.NewSignal(""),
		rightEnc:        ui.NewSignal(fileutil.UTF8),
		inline:          ui.NewSignal(inlineModes[0]),
		layout:          ui.NewSignal(int(editor.DiffSplit)),
		wrap:            ui.NewSignal(false),
		expandUnchanged: ui.NewSignal(false),
		lineDetail:      ui.NewSignal[*lineDetailPanel](nil),
		loading:         ui.NewSignal(false),
		binary:          ui.NewSignal(false),
		err:             ui.NewSignal(""),
		rules:           newRuleView(),
		settings:        newRuleSettings(nil),
	}
}

// TestLineDetailOpensAndApplies drives a real textSession headlessly:
// selecting a changed line must open the panel seeded with that line's
// text on each side, and editing+applying must write the result back
// into the main diff buffers (which is what save() later persists).
func TestLineDetailOpensAndApplies(t *testing.T) {
	s := newTestTextSession()
	old := editor.NewBuffer("line one\nhello world\nline three\n")
	nw := editor.NewBuffer("line one\nhello mycompare\nline three\n")
	s.diff = ui.NewSignalFunc[*editor.DiffState](s.newDiff(old, nw), nil)

	tt := ui.NewTester(func() {
		s.View()
	}, 1200, 800)
	tt.Frame()

	if s.lineDetail.Peek() != nil {
		t.Fatalf("panel open before any selection")
	}

	// Select line 1 (0-based) on the New side directly, as a click on
	// line 2 of the right pane would: this exercises the same callback
	// MyGo's own line-number click wires to OnLineSelection, without
	// depending on exact pixel coordinates of a diff viewer this test
	// does not otherwise control.
	s.openLineDetail(editor.DiffLineRange{Side: editor.DiffNew, Start: 1, End: 1})
	tt.Frame()

	p := s.lineDetail.Peek()
	if p == nil {
		t.Fatalf("openLineDetail did not open the panel")
	}
	if !p.oldOK || !p.newOK {
		t.Fatalf("expected both sides present for a changed (not added/deleted) line, got oldOK=%v newOK=%v", p.oldOK, p.newOK)
	}
	gotOld := p.oldState.Buffer.String()
	gotNew := p.newState.Buffer.String()
	if gotOld != "hello world\n" {
		t.Fatalf("old side seeded with %q, want %q", gotOld, "hello world\n")
	}
	if gotNew != "hello mycompare\n" {
		t.Fatalf("new side seeded with %q, want %q", gotNew, "hello mycompare\n")
	}

	// Edit both sides in the panel, then apply: the main buffers must
	// show the edited text at the same line, surrounding lines intact.
	p.oldState.Buffer.Set("hello EDITED-OLD\n")
	p.newState.Buffer.Set("hello EDITED-NEW\n")
	s.applyLineDetail()
	tt.Frame()

	if s.lineDetail.Peek() != nil {
		t.Fatalf("panel still open after apply")
	}
	wantOld := "line one\nhello EDITED-OLD\nline three\n"
	wantNew := "line one\nhello EDITED-NEW\nline three\n"
	d := s.diff.Peek()
	if got := d.Old.String(); got != wantOld {
		t.Fatalf("Old buffer after apply = %q, want %q", got, wantOld)
	}
	if got := d.New.String(); got != wantNew {
		t.Fatalf("New buffer after apply = %q, want %q", got, wantNew)
	}
}

// TestLineDetailAddedLineHasNoOldSide checks the other branch: selecting
// a line that exists only on one side (an added or deleted hunk) must
// mark the other side absent rather than inventing content for it.
func TestLineDetailAddedLineHasNoOldSide(t *testing.T) {
	s := newTestTextSession()
	old := editor.NewBuffer("kept\n")
	nw := editor.NewBuffer("kept\nbrand new line\n")
	s.diff = ui.NewSignalFunc[*editor.DiffState](s.newDiff(old, nw), nil)

	tt := ui.NewTester(func() { s.View() }, 1200, 800)
	tt.Frame()

	s.openLineDetail(editor.DiffLineRange{Side: editor.DiffNew, Start: 1, End: 1})
	tt.Frame()

	p := s.lineDetail.Peek()
	if p == nil {
		t.Fatalf("panel did not open")
	}
	if p.oldOK {
		t.Fatalf("an added line must have oldOK = false, got true")
	}
	if !p.newOK {
		t.Fatalf("the new side of an added line must be present")
	}
	if got := p.newState.Buffer.String(); got != "brand new line\n" {
		t.Fatalf("new side seeded with %q", got)
	}
}
