// "Assign to…" (the context menu of a file): changing which application the system opens a kind of file with (Enter,
// a double click, Open). It changes the system's own association for the file's whole type, so it is done only on the
// user's say-so.
//   - macOS: LaunchServices' default handler of the file's type (LSSetDefaultRoleHandlerForContentType, through osascript).
//   - Linux and the BSDs: `xdg-mime default <app>.desktop <mime type>`, which writes ~/.config/mimeapps.list.
//   - Windows: the default can only be stored by the system's own dialog (the registry's UserChoice is protected by a
//     hash), so there is no direct way; SettingsCommands shows that dialog, with its "Always" button (Windows 10: the box
//     "Always use this app").
//
// SettingsCommand is also the way to the system's own place for this on every system, for when SetDefaultApp can't.
package launch

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// menuVerbOpenAs is the verb of "Choose another app" in the right-click menu of a file in Explorer. It belongs to the
// menu, not to the file's type, so it is run through the menu (shellExecute in proc_windows.go).
const menuVerbOpenAs = "openas"

// macSetDefaultScript sets the default handler of the file's type (argv[0]) to the app bundle in argv[1] and prints
// "OK <type> <bundle id>", or "ERR <why>".
const macSetDefaultScript = `function run(argv){ObjC.import("AppKit");ObjC.import("CoreServices");` +
	`var b=$.NSBundle.bundleWithPath(argv[1]);if(b.isNil())return "ERR no such app";` +
	`var id=ObjC.unwrap(b.bundleIdentifier);if(!id)return "ERR the app has no bundle id";` +
	`var t=ObjC.unwrap($.NSWorkspace.sharedWorkspace.typeOfFileError(argv[0],null));if(!t)return "ERR unknown file type";` +
	`var s=$.LSSetDefaultRoleHandlerForContentType($(t),0xFFFFFFFF,$(id));return s===0?"OK "+t+" "+id:"ERR LaunchServices status "+s}`

// SetDefaultApp makes app the system's default for the type of the file at path. ErrUnsupported where the system has no
// way another program can use (Windows).
func (l *Launcher) SetDefaultApp(path string, app App) error {
	switch {
	case l.darwin():
		return l.macSetDefault(path, app)
	case l.windows():
		return ErrUnsupported
	default:
		return l.xdgSetDefault(path, app)
	}
}

func (l *Launcher) macSetDefault(path string, app App) error {
	if l.Output == nil {
		return ErrUnsupported
	}
	if !strings.HasSuffix(strings.ToLower(app.Path), ".app") {
		return errors.New("that is not an application")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := l.Output(ctx, Command{Path: "/usr/bin/osascript", Args: []string{"-l", "JavaScript", "-e", macSetDefaultScript, path, app.Path}})
	return macSetDefaultResult(string(out), err)
}

// macSetDefaultResult reads the script's answer.
func macSetDefaultResult(out string, err error) error {
	out = strings.TrimSpace(out)
	if strings.HasPrefix(out, "OK ") {
		return nil
	}
	if strings.HasPrefix(out, "ERR ") {
		return errors.New(strings.TrimPrefix(out, "ERR "))
	}
	if err != nil {
		return err
	}
	return errors.New("the system did not say whether it changed the default")
}

// xdgMimeCommand is the command that makes a .desktop file the default for a MIME type.
func xdgMimeCommand(desktopFile, mimeType string) Command {
	return Command{Path: "xdg-mime", Args: []string{"default", filepath.Base(desktopFile), mimeType}}
}

func (l *Launcher) xdgSetDefault(path string, app App) error {
	if l.Output == nil {
		return ErrUnsupported
	}
	if !strings.HasSuffix(app.Path, ".desktop") {
		return errors.New("that is not an application")
	}
	if l.LookPath != nil {
		if _, err := l.LookPath("xdg-mime"); err != nil {
			return ErrUnsupported
		}
	}
	mimeType := MIMEType(path)
	if mimeType == "" || mimeType == "inode/directory" {
		return errors.New("this kind of file has no type to assign")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if out, err := l.Output(ctx, xdgMimeCommand(app.Path, mimeType)); err != nil {
		if s := strings.TrimSpace(string(out)); s != "" {
			return fmt.Errorf("%s", s)
		}
		return err
	}
	return nil
}

// SettingsCommands returns the commands that open the system's own place for choosing the default app of the file at
// path, the one to try first first (Linux: the desktop's own settings, whichever is installed). Windows: the system's
// "Open with" dialog. It only offers "Always" when it is opened as Explorer opens it, by the verb "openas" of the file's
// right-click menu; from OpenAs_RunDLL, OpenWith.exe or SHOpenWithDialog it has "Just once" alone (Windows ignores their
// registration flags since Windows 10), so that is only the fallback.
func (l *Launcher) SettingsCommands(path string) []Command {
	switch {
	case l.windows():
		return []Command{
			{Path: path, Verb: menuVerbOpenAs},
			{Path: "rundll32.exe", Params: "shell32.dll,OpenAs_RunDLL " + path},
		}
	case l.darwin():
		// Finder's Get Info window: its "Open with" has "Change All…" for the type.
		const script = `on run argv
tell application "Finder"
activate
open information window of (POSIX file (item 1 of argv) as alias)
end tell
end run`
		return []Command{{Path: "/usr/bin/osascript", Args: []string{"-e", script, path}}}
	default:
		return []Command{
			{Path: "gnome-control-center", Args: []string{"default-apps"}},
			{Path: "kcmshell6", Args: []string{"kcm_componentchooser"}},
			{Path: "kcmshell5", Args: []string{"componentchooser"}},
			{Path: "systemsettings", Args: []string{"kcm_componentchooser"}},
		}
	}
}

// OpenSettings opens the system's own place for choosing the default app (see SettingsCommands): the first of them
// that exists.
func (l *Launcher) OpenSettings(path string) error {
	var last error = ErrUnsupported
	for _, c := range l.SettingsCommands(path) {
		if !l.windows() && !l.darwin() && l.LookPath != nil {
			if _, err := l.LookPath(c.Path); err != nil {
				continue
			}
		}
		if l.darwin() && l.Output != nil { // osascript with arguments: run it and wait, to report a refusal
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if out, err := l.Output(ctx, c); err != nil {
				if s := strings.TrimSpace(string(out)); s != "" {
					return errors.New(s)
				}
				return err
			}
			return nil
		}
		if err := l.start(c); err != nil {
			last = err
			continue
		}
		return nil
	}
	return last
}
