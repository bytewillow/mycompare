package merge3

import "testing"

func TestCleanMerge(t *testing.T) {
	base := "a\nb\nc\nd\ne\n"
	left := "a\nB\nc\nd\ne\n"  // changes b
	right := "a\nb\nc\nd\nE\n" // changes e
	r := Merge(base, left, right)
	if r.Conflicts != 0 {
		t.Fatalf("conflicts = %d", r.Conflicts)
	}
	if got, want := r.Text(), "a\nB\nc\nd\nE\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSameChange(t *testing.T) {
	r := Merge("a\nb\nc\n", "a\nX\nc\n", "a\nX\nc\n")
	if r.Conflicts != 0 || r.Text() != "a\nX\nc\n" {
		t.Fatalf("got %q with %d conflicts", r.Text(), r.Conflicts)
	}
}

func TestConflictAndResolve(t *testing.T) {
	r := Merge("a\nb\nc\n", "a\nL\nc\n", "a\nR\nc\n")
	if r.Conflicts != 1 {
		t.Fatalf("conflicts = %d", r.Conflicts)
	}
	text := r.Text()
	blocks := Blocks(text)
	if len(blocks) != 1 {
		t.Fatalf("blocks = %d in %q", len(blocks), text)
	}
	b := blocks[0]
	if len(b.Left) != 1 || b.Left[0] != "L\n" || len(b.Right) != 1 || b.Right[0] != "R\n" || b.Base[0] != "b\n" {
		t.Fatalf("block = %+v", b)
	}
	for ch, want := range map[Choice]string{
		TakeLeft:      "a\nL\nc\n",
		TakeRight:     "a\nR\nc\n",
		TakeBase:      "a\nb\nc\n",
		LeftThenRight: "a\nL\nR\nc\n",
		RightThenLeft: "a\nR\nL\nc\n",
	} {
		got, ok := Resolve(text, 0, ch)
		if !ok || got != want {
			t.Errorf("Resolve(%d) = %q, want %q", ch, got, want)
		}
	}
}

func TestInsertions(t *testing.T) {
	r := Merge("a\nb\n", "x\na\nb\n", "a\nb\ny\n")
	if r.Conflicts != 0 || r.Text() != "x\na\nb\ny\n" {
		t.Fatalf("got %q with %d conflicts", r.Text(), r.Conflicts)
	}
}

func TestNoFinalNewline(t *testing.T) {
	r := Merge("a\nb", "a\nL", "a\nR")
	text := r.Text()
	if len(Blocks(text)) != 1 {
		t.Fatalf("no block in %q", text)
	}
}
