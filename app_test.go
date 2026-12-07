package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mycompare/internal/store"
)

// TestRestoreOnStartupRespectsSettingAndEnv covers the three cases
// restoreOnStartup must tell apart: no store at all (sessions never
// persist, so there is nothing to skip restoring), a store with the
// setting on (the default) or off, and the env var overriding either.
func TestRestoreOnStartupRespectsSettingAndEnv(t *testing.T) {
	a := newApp(false)
	if !a.restoreOnStartup() {
		t.Error("with no store at all, restoreOnStartup must be true (restoreSession is itself a no-op then)")
	}

	a.store = store.Open(t.TempDir())
	if !a.restoreOnStartup() {
		t.Error("a fresh store (NoRestore defaults to false) must restore")
	}

	a.store.Data.NoRestore = true
	if a.restoreOnStartup() {
		t.Error("NoRestore = true must turn restoring off")
	}

	a.store.Data.NoRestore = false
	t.Setenv("MYCOMPARE_NO_RESTORE", "1")
	if a.restoreOnStartup() {
		t.Error("MYCOMPARE_NO_RESTORE must turn restoring off even when the setting is on")
	}
}

// TestPersistLogsAndToastsOnSaveFailure drives a real save failure (the
// store's directory is blocked by a plain file where a directory needs
// to be, so os.MkdirAll inside Save fails) and checks the failure is
// not silently swallowed: a toast appears when the window is still
// around, and does not when it is not — the OnBeforeQuit case, where a
// toast would never be seen anyway.
func TestPersistLogsAndToastsOnSaveFailure(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocked")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Save's os.MkdirAll(filepath.Dir(path), ...) must fail: path's
	// directory is the plain file above, not a directory.
	s := store.Open(filepath.Join(blocker, "sub"))

	a := newApp(false)
	a.store = s
	a.persist() // a.win is nil, and a.ctx is nil (no view ran): must not panic, and must queue no toast.
	if len(a.pendingToasts) != 0 {
		t.Errorf("no window yet (the OnBeforeQuit shape): got toasts %v, want none", a.pendingToasts)
	}

	a.win = new(mygo.Window)
	a.persist()
	if len(a.pendingToasts) == 0 {
		t.Fatal("a save failure with a window present (but no ctx, as in this test) must still queue a toast")
	}
}

// TestStartupSettingCheckboxTogglesAndPersists drives the real home
// page headlessly: unchecking "启动时恢复上次的标签页" must flip
// NoRestore and save it to disk immediately, not just in memory —
// otherwise quitting without opening any tab (so persist() never runs
// otherwise) would lose the preference.
func TestStartupSettingCheckboxTogglesAndPersists(t *testing.T) {
	dir := t.TempDir()
	a := newApp(false)
	a.store = store.Open(dir)

	tt := ui.NewTester(func() { a.view() }, 1200, 800)
	tt.Frame()

	if a.store.Data.NoRestore {
		t.Fatal("a fresh store must default to restoring (NoRestore = false)")
	}
	if err := tt.Click("启动时恢复上次的标签页"); err != nil {
		t.Fatalf("could not click the checkbox: %v", err)
	}
	tt.Frame()

	if !a.store.Data.NoRestore {
		t.Fatal("unchecking the box must set NoRestore = true")
	}
	// Persisted immediately, not only on the next persist() call.
	reopened := store.Open(dir)
	if !reopened.Data.NoRestore {
		t.Fatal("the setting must be saved to disk right when toggled")
	}
}
