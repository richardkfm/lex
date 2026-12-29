//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// A machine saved in the settings opens from the palette by its label,
// in its directory, and its panes take its label and color; one to open
// at launch gets a tab as Lex starts.
func TestSavedMachine(t *testing.T) {
	saved := prefs
	t.Cleanup(func() { prefs = saved })
	prefs = settings{FontSize: defaultFontSize}
	a, tt := newRemoteTestApp(t)
	home := os.Getenv("FAKE_HOME")
	if err := os.MkdirAll(filepath.Join(home, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	click := clicker(t, tt)
	click("Settings")
	click("Machines")
	click("Add Machine")
	tt.Frame()
	tt.Type("Build box")
	// A host ssh does not take is refused, and may be put right.
	if err := tt.Focus("Machine's host"); err != nil {
		t.Fatal(err)
	}
	a.machineDraft.host.Set("bad host")
	click("Save")
	if a.machineDraft == nil || a.machineDraft.err == "" || len(prefs.Machines) != 0 {
		t.Fatal("a bad host was saved")
	}
	a.machineDraft.host.Set("")
	for _, f := range []struct{ field, text string }{{"Machine's host", "test-host"}, {"Machine's start directory", "~/src"}} {
		if err := tt.Focus(f.field); err != nil {
			t.Fatal(err)
		}
		tt.Type(f.text)
	}
	click("Blue")
	click("Open at launch")
	click("Save")
	want := machine{Label: "Build box", Host: "test-host", Color: "blue", Dir: "~/src", AtLaunch: true}
	if len(prefs.Machines) != 1 || prefs.Machines[0] != want {
		t.Fatalf("saved machines %+v, want %+v", prefs.Machines, want)
	}
	if b, _ := os.ReadFile(settingsPath()); !strings.Contains(string(b), `"label": "Build box"`) {
		t.Errorf("settings.json has no machine: %s", b)
	}
	a.settingsOpen.Set(false)

	// The palette offers it by its label.
	a.openHostPalette()
	tt.Frame()
	tt.Type("build")
	tt.Frame()
	if items := a.hostItems("build"); len(items) == 0 || items[0].title != "Build box" {
		t.Fatalf("the palette's hosts for %q: %+v", "build", items)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tab := a.tab()
	if tab.Host != "test-host" {
		t.Fatalf("the tab is on %q", tab.Host)
	}
	p := tab.Focus
	waitFor(t, tt, "the shell in ~/src", func() bool {
		return paneShows(p, testShell.prompt) && p.info.Dir == filepath.Join(home, "src")
	})
	if _, detail := p.label(); !strings.HasPrefix(detail, "Build box") {
		t.Errorf("the pane's label %q does not name the machine", detail)
	}
	k := colorsFor(true)
	if tn := p.tint(k); !tn.on || tn.chip != "Build box" || tn.col != k.blue {
		t.Errorf("the pane's tint %+v", tn)
	}
	// The tint shows with remote panes' off: the user chose the color.
	prefs.NoTintRemote = true
	if tn := p.tint(k); !tn.on {
		t.Error("no tint with remote tints off")
	}

	// Lex starting opens a tab on it, unless one is restored.
	n := len(a.tabs)
	a.openMachines()
	if len(a.tabs) != n {
		t.Errorf("a second tab on the machine at launch")
	}
	a.closeTab(tab)
	active := a.active
	a.openMachines()
	if last := a.tabs[len(a.tabs)-1]; last.Host != "test-host" || a.active != active {
		t.Errorf("at launch: the last tab is on %q, the active tab moved from %d to %d", last.Host, active, a.active)
	}
}
