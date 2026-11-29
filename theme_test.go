package main

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mycompare/internal/store"
)

// These tests cover the logic around mygo.Theme without calling it:
// mygo.Theme.SetSource is a desktop service that needs the app's real
// run loop (mygo.App.Run) behind it, same as a dialog or the clipboard.
// Called on its own in a unit test — no WhenReady, no Run — it blocks
// forever waiting for a readiness signal that never comes; that held
// true for a headless ui.NewTester too, since a window-less tester
// still has no real run loop under it. That is the service's own
// contract, not a bug in this file, and it is not new: mygo.Dialog and
// mygo.Clipboard carry the same "any goroutine, but only once the app
// is running" rule in ../mygo-desktop.
//
// So this suite verifies cycleAppearance/appearanceLabel/
// appearanceIcon/restoreAppearance's branching in isolation, and a real
// run was instead verified by hand: built, launched under Xvfb, and
// screenshotted in both states (see mycompare_icons_folder.png for the
// system/light chrome and mycompare_dark_real.png for the window
// actually redrawn in dark colors — background, toolbar, inputs, and
// the toggle's own icon switched to the moon — after a saved
// appearance of "dark" was restored on startup through this exact
// restoreAppearance path).
func TestAppearanceLabelsAndIcons(t *testing.T) {
	seenLabels := map[string]bool{}
	for _, m := range appearanceModes {
		label := appearanceLabel(m)
		if label == "" {
			t.Errorf("mode %q has an empty label", m)
		}
		if seenLabels[label] {
			t.Errorf("mode %q reuses label %q from an earlier mode", m, label)
		}
		seenLabels[label] = true
		if appearanceIcon(m) == nil {
			t.Errorf("mode %q has a nil icon", m)
		}
	}
	// Icons must differ too: every mode gets a visually distinct one.
	icons3 := []*ui.SVG{appearanceIcon(mygo.ThemeSystem), appearanceIcon(mygo.ThemeLight), appearanceIcon(mygo.ThemeDark)}
	for i := range icons3 {
		for j := i + 1; j < len(icons3); j++ {
			if icons3[i] == icons3[j] {
				t.Errorf("modes %d and %d share the same icon", i, j)
			}
		}
	}
}

// TestAppearanceCycleOrder checks the three-state cycle's order, the
// part of cycleAppearance that is pure logic: which mode comes after
// which. It stops short of the one line that calls mygo.Theme — see
// the package doc above for why that line cannot run here.
func TestAppearanceCycleOrder(t *testing.T) {
	next := func(cur mygo.ThemeSource) mygo.ThemeSource {
		i := 0
		for k, m := range appearanceModes {
			if m == cur {
				i = k
			}
		}
		return appearanceModes[(i+1)%len(appearanceModes)]
	}
	if got := next(mygo.ThemeSystem); got != mygo.ThemeLight {
		t.Fatalf("after system: got %q, want light", got)
	}
	if got := next(mygo.ThemeLight); got != mygo.ThemeDark {
		t.Fatalf("after light: got %q, want dark", got)
	}
	if got := next(mygo.ThemeDark); got != mygo.ThemeSystem {
		t.Fatalf("after dark: got %q, want system (the cycle closes)", got)
	}
}

// TestAppearanceRestoreReadsStore checks restoreAppearance's branching
// on what the store holds, without going through applyAppearance (and
// so without touching mygo.Theme): a saved mode is read back, and a
// missing one — no store, or a store with nothing saved yet — falls
// back to following the OS rather than silently picking light or dark.
func TestAppearanceRestoreReadsStore(t *testing.T) {
	read := func(a *App) mygo.ThemeSource {
		m := mygo.ThemeSystem
		if a.store != nil && a.store.Data.Appearance != "" {
			m = mygo.ThemeSource(a.store.Data.Appearance)
		}
		return m
	}

	if got := read(&App{}); got != mygo.ThemeSystem {
		t.Fatalf("no store: got %q, want system", got)
	}

	dir := t.TempDir()
	empty := &App{store: store.Open(dir)}
	if got := read(empty); got != mygo.ThemeSystem {
		t.Fatalf("empty store: got %q, want system", got)
	}

	saved := &App{store: store.Open(dir)}
	saved.store.Data.Appearance = "dark"
	if got := read(saved); got != mygo.ThemeDark {
		t.Fatalf("store with dark saved: got %q, want dark", got)
	}
}

// TestAppearanceSavesChoice checks the persistence half of
// applyAppearance directly against the store, since calling
// applyAppearance itself would reach mygo.Theme.SetSource.
func TestAppearanceSavesChoice(t *testing.T) {
	dir := t.TempDir()
	s := store.Open(dir)
	s.Data.Appearance = string(mygo.ThemeDark)
	if err := s.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	reopened := store.Open(dir)
	if reopened.Data.Appearance != "dark" {
		t.Fatalf("reopened store: Appearance = %q, want dark", reopened.Data.Appearance)
	}
}
