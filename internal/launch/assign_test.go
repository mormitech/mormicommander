package launch

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestSetDefaultAppMac(t *testing.T) {
	var got Command
	l := &Launcher{OS: "darwin", Output: func(_ context.Context, c Command) ([]byte, error) {
		got = c
		return []byte("OK public.flac org.videolan.vlc\n"), nil
	}}
	if err := l.SetDefaultApp("/m/a.flac", App{Path: "/Applications/VLC.app"}); err != nil {
		t.Fatal(err)
	}
	if got.Path != "/usr/bin/osascript" || got.Args[len(got.Args)-2] != "/m/a.flac" || got.Args[len(got.Args)-1] != "/Applications/VLC.app" {
		t.Errorf("command %#v", got)
	}
	if err := l.SetDefaultApp("/m/a.flac", App{Path: "/usr/bin/vlc"}); err == nil {
		t.Error("a program that is no .app must be refused")
	}
	l.Output = func(context.Context, Command) ([]byte, error) { return []byte("ERR LaunchServices status -54\n"), nil }
	if err := l.SetDefaultApp("/m/a.flac", App{Path: "/Applications/VLC.app"}); err == nil || !strings.Contains(err.Error(), "-54") {
		t.Errorf("the script's refusal must come back: %v", err)
	}
}

func TestSetDefaultAppLinux(t *testing.T) {
	dir := t.TempDir()
	f := dir + "/a.txt"
	writeFile(t, f, "hello", 0o644)
	var got Command
	l := &Launcher{OS: "linux", LookPath: func(s string) (string, error) { return "/usr/bin/" + s, nil },
		Output: func(_ context.Context, c Command) ([]byte, error) { got = c; return nil, nil }}
	if err := l.SetDefaultApp(f, App{Path: "/usr/share/applications/org.gnome.gedit.desktop"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"default", "org.gnome.gedit.desktop", "text/plain"}
	if got.Path != "xdg-mime" || strings.Join(got.Args, " ") != strings.Join(want, " ") {
		t.Errorf("command %#v", got)
	}
	l.LookPath = func(string) (string, error) { return "", errors.New("no") }
	if err := l.SetDefaultApp(f, App{Path: "/x/a.desktop"}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("without xdg-mime: %v", err)
	}
}

func TestSetDefaultAppWindowsIsTheDialog(t *testing.T) {
	l := &Launcher{OS: "windows"}
	if err := l.SetDefaultApp(`C:\a.txt`, App{}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("Windows has no direct way: %v", err)
	}
	cs := l.SettingsCommands(`C:\a.txt`)
	// first the verb of the file's right-click menu (the only way that offers "Always"), then the plain dialog
	if len(cs) != 2 || cs[0].Path != `C:\a.txt` || cs[0].Verb != "openas" ||
		cs[1].Path != "rundll32.exe" || !strings.Contains(cs[1].Params, `OpenAs_RunDLL C:\a.txt`) {
		t.Errorf("settings %#v", cs)
	}
	var started []Command
	l.Start = func(c Command) error {
		started = append(started, c)
		if c.Verb != "" {
			return errors.New("no menu")
		}
		return nil
	}
	if err := l.OpenSettings(`C:\a.txt`); err != nil || len(started) != 2 {
		t.Errorf("without the menu verb: started %#v, err %v", started, err)
	}
}

func TestOpenSettingsLinuxTakesTheFirstInstalled(t *testing.T) {
	var started []Command
	l := &Launcher{OS: "linux", Start: func(c Command) error { started = append(started, c); return nil },
		LookPath: func(s string) (string, error) {
			if s == "kcmshell6" {
				return "/usr/bin/kcmshell6", nil
			}
			return "", errors.New("no")
		}}
	if err := l.OpenSettings("/a.txt"); err != nil || len(started) != 1 || started[0].Path != "kcmshell6" {
		t.Errorf("started %#v, err %v", started, err)
	}
	l.LookPath = func(string) (string, error) { return "", errors.New("no") }
	if err := l.OpenSettings("/a.txt"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("no settings program: %v", err)
	}
}
