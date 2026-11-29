package dircmp

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mycompare/internal/rules"
)

func write(t *testing.T, root, rel, text string, mtime time.Time) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) (string, string) {
	l, r := t.TempDir(), t.TempDir()
	old := time.Now().Add(-time.Hour)
	now := time.Now()
	write(t, l, "same.txt", "x", old)
	write(t, r, "same.txt", "x", old)
	write(t, l, "changed.txt", "left, newer", now)
	write(t, r, "changed.txt", "right", old)
	write(t, l, "only-left/a.txt", "a", old)
	write(t, r, "only-right.txt", "b", old)
	write(t, l, "sub/deep.txt", "1", old)
	write(t, r, "sub/deep.txt", "2", old) // same size and time, other bytes
	write(t, l, ".git/HEAD", "ref", old)
	return l, r
}

func TestCompare(t *testing.T) {
	l, r := setup(t)
	res, err := Compare(context.Background(), l, r, Options{Mode: Content, Exclude: ParseExclude(".git; *.tmp")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Status{
		"same.txt":        Same,
		"changed.txt":     Different,
		"only-left":       LeftOnly,
		"only-left/a.txt": LeftOnly,
		"only-right.txt":  RightOnly,
		"sub":             Different,
		"sub/deep.txt":    Different,
		"":                Different,
	}
	for rel, st := range want {
		n := res.Nodes[rel]
		if n == nil {
			t.Fatalf("%q missing", rel)
		}
		if n.Status != st {
			t.Errorf("%q: %v, want %v", rel, n.Status, st)
		}
	}
	if res.Nodes[".git"] != nil {
		t.Error(".git not excluded")
	}
	if res.Nodes["changed.txt"].Newer != -1 {
		t.Error("left should be newer")
	}
	quick, _ := Compare(context.Background(), l, r, Options{Mode: Quick}, nil)
	if quick.Nodes["sub/deep.txt"].Status != Same {
		t.Error("quick mode should take equal size and time as same")
	}
}

func TestMirror(t *testing.T) {
	l, r := setup(t)
	opt := Options{Mode: Content, Exclude: []string{".git"}}
	res, _ := Compare(context.Background(), l, r, opt, nil)
	plan := Plan(res, MirrorRight)
	if errs := Execute(context.Background(), l, r, plan, nil, nil); len(errs) > 0 {
		t.Fatal(errs)
	}
	again, _ := Compare(context.Background(), l, r, opt, nil)
	if again.Nodes[""].Status != Same {
		for rel, n := range again.Nodes {
			if n.Status != Same {
				t.Errorf("%q still %v", rel, n.Status)
			}
		}
	}
}

func TestUpdateKeepsNewer(t *testing.T) {
	l, r := setup(t)
	res, _ := Compare(context.Background(), l, r, Options{Mode: Content}, nil)
	for _, a := range Plan(res, UpdateLeft) {
		if a.Rel == "changed.txt" {
			t.Fatal("UpdateLeft must not overwrite the newer left file")
		}
		if a.Kind.IsDelete() {
			t.Fatal("update modes never delete")
		}
	}
}

func TestRulesMakeMinor(t *testing.T) {
	l, r := t.TempDir(), t.TempDir()
	old := time.Now().Add(-time.Hour)
	write(t, l, "a.go", "package a\n\n// old comment\nfunc F() {}\n", old)
	write(t, r, "a.go", "package a\n\n// a new, longer comment\nfunc F()  {}\n", old)
	write(t, l, "b.go", "package b\nconst X = 1\n", old)
	write(t, r, "b.go", "package b\nconst X = 2\n", old)
	rs := rules.Rules{IgnoreComments: true, IgnoreSpace: true}.MustCompile()
	res, err := Compare(context.Background(), l, r, Options{Mode: Content, Rules: rs, Workers: 2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st := res.Nodes["a.go"].Status; st != Minor {
		t.Errorf("a.go: %v, want 次要差异", st)
	}
	if st := res.Nodes["b.go"].Status; st != Different {
		t.Errorf("b.go: %v, want 不同", st)
	}
	if res.Stats.Minor != 1 || res.Stats.Different != 1 {
		t.Errorf("stats %+v", res.Stats)
	}
	for _, a := range Plan(res, MirrorRight) {
		if a.Rel == "a.go" {
			t.Error("a minor difference is not synchronized")
		}
	}
}

func TestTolerance(t *testing.T) {
	l, r := t.TempDir(), t.TempDir()
	now := time.Now().Truncate(time.Second)
	write(t, l, "f", "x", now)
	write(t, r, "f", "x", now.Add(5*time.Second))
	loose, _ := Compare(context.Background(), l, r, Options{TimeTolerance: 10 * time.Second}, nil)
	strict, _ := Compare(context.Background(), l, r, Options{TimeTolerance: time.Second}, nil)
	if loose.Nodes["f"].Status != Same || strict.Nodes["f"].Status != Different {
		t.Errorf("loose %v, strict %v", loose.Nodes["f"].Status, strict.Nodes["f"].Status)
	}
}

func TestRemover(t *testing.T) {
	l, r := setup(t)
	res, _ := Compare(context.Background(), l, r, Options{}, nil)
	var removed []string
	fake := func(p string) error { removed = append(removed, p); return nil }
	Execute(context.Background(), l, r, Plan(res, MirrorRight), fake, nil)
	if len(removed) != 1 || filepath.Base(removed[0]) != "only-right.txt" {
		t.Errorf("removed %v", removed)
	}
	if _, err := os.Stat(filepath.Join(r, "only-right.txt")); err != nil {
		t.Error("the remover, not os.RemoveAll, deletes")
	}
}
