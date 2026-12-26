package netbrowse

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func discover(ctx context.Context) ([]Server, string) { return discoverWindows(ctx, bonjourSystem) }

func watch(ctx context.Context, emit func(Event)) string {
	return watchWindows(ctx, bonjourSystem, emit)
}

var bonjourSystem = bonjourAPI{browse: browseBonjour, resolve: resolveBonjour}

var (
	mpr                       = windows.NewLazySystemDLL("mpr.dll")
	procWNetAddConnection2W   = mpr.NewProc("WNetAddConnection2W")
	procWNetCancelConnection2 = mpr.NewProc("WNetCancelConnection2W")
)

const (
	resourcetypeDisk               = 0x1
	connectUpdateProfile           = 0x1
	connectTemporary               = 0x4
	errorSessionCredentialConflict = 1219
	errorAlreadyAssigned           = 85
	errorGuestLogonBlocked         = 1272 // ERROR_SMB_GUEST_LOGON_BLOCKED
)

// netResource is NETRESOURCEW.
type netResource struct {
	Scope, Type, DisplayType, Usage uint32
	LocalName, RemoteName           *uint16
	Comment, Provider               *uint16
}

// Mount connects t: with a drive letter it maps the share (reconnected at sign-in when Persistent); without one it
// connects the UNC path, which Explorer and the panels then open directly. Without a user name Windows uses the
// signed-in user's credentials; a server that doesn't know that user may let them in as a guest, which today's Windows
// refuses. Signing in as the user "guest" by name is an ordinary login, so that is tried then.
func Mount(ctx context.Context, t Target, c Creds, o MountOptions) (Mounted, error) {
	if t.Share == "" {
		return Mounted{}, errors.New("choose a share first")
	}
	unc := t.UNC()
	if t.Kind == "nfs" {
		unc = `\\` + t.Host + strings.ReplaceAll(t.Share, "/", `\`) // the Windows NFS client takes \\host\export
	}
	letter := strings.ToUpper(strings.TrimSuffix(strings.TrimSpace(o.Letter), `\`))
	if letter != "" && (len(letter) != 2 || letter[1] != ':' || letter[0] < 'A' || letter[0] > 'Z') {
		return Mounted{}, fmt.Errorf("%q is not a drive letter", o.Letter)
	}
	if letter == "" && c.User == "" {
		// nothing to connect: Windows signs in by itself when the path is opened
		if t.Kind == "smb" && guestMayHelp(openFolder(unc)) && connectShare(unc, "", Creds{User: "guest"}, connectTemporary) == 0 {
			return Mounted{Path: unc, Made: true}, nil
		}
		return Mounted{Path: unc}, nil // (when it can't be opened, the panel shows Windows' own reason)
	}
	flags := uint32(connectTemporary)
	if o.Persistent && letter != "" {
		flags = connectUpdateProfile
	}
	r := connectShare(unc, letter, c, flags)
	if t.Kind == "smb" && c.User == "" && guestMayHelp(r) && connectShare(unc, letter, Creds{User: "guest"}, flags) == 0 {
		r = 0
	}
	switch r {
	case 0:
	case windows.ERROR_ACCESS_DENIED:
		return Mounted{}, ErrRefused
	case windows.ERROR_LOGON_FAILURE, windows.ERROR_INVALID_PASSWORD:
		return Mounted{}, ErrAuth
	case errorSessionCredentialConflict:
		if letter == "" {
			return Mounted{Path: unc}, nil // already connected with other credentials: the UNC path works as it is
		}
		return Mounted{}, errors.New("Windows is already connected to this server as another user; disconnect it first")
	case errorAlreadyAssigned:
		return Mounted{}, fmt.Errorf("%s is already in use", letter)
	default:
		return Mounted{}, fmt.Errorf("Windows could not connect to %s: %v", unc, r)
	}
	if letter != "" {
		return Mounted{Path: letter + `\`, Made: true}, nil
	}
	return Mounted{Path: unc, Made: true}, nil
}

// guestMayHelp says whether err is Windows refusing to be let in as a guest, or the server refusing the signed-in user.
func guestMayHelp(err error) bool {
	return errors.Is(err, syscall.Errno(errorGuestLogonBlocked)) || errors.Is(err, windows.ERROR_LOGON_FAILURE)
}

// openFolder tries whether a folder can be opened.
func openFolder(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err = f.Readdirnames(1); err == io.EOF {
		return nil
	}
	return err
}

// connectShare connects a UNC path, to a drive letter unless that is ""; 0 means it worked.
func connectShare(unc, letter string, c Creds, flags uint32) syscall.Errno {
	remote, _ := windows.UTF16PtrFromString(unc)
	nr := netResource{Type: resourcetypeDisk, RemoteName: remote}
	if letter != "" {
		nr.LocalName, _ = windows.UTF16PtrFromString(letter)
	}
	var user, pass *uint16
	if c.User != "" {
		name := c.User
		if c.Domain != "" && !strings.ContainsAny(name, `\@`) {
			name = c.Domain + `\` + name
		}
		user, _ = windows.UTF16PtrFromString(name)
		pass, _ = windows.UTF16PtrFromString(c.Password)
	}
	r, _, _ := procWNetAddConnection2W.Call(uintptr(unsafe.Pointer(&nr)), uintptr(unsafe.Pointer(pass)), uintptr(unsafe.Pointer(user)), uintptr(flags))
	return syscall.Errno(r)
}

// Unmount disconnects a mapped drive ("Z:\") or a connected UNC path, and forgets it for the next sign-in.
func Unmount(ctx context.Context, path string) error {
	name := strings.TrimRight(path, `\`)
	if len(name) == 2 && name[1] == ':' {
		name = strings.ToUpper(name)
	}
	p, _ := windows.UTF16PtrFromString(name)
	r, _, _ := procWNetCancelConnection2.Call(uintptr(unsafe.Pointer(p)), connectUpdateProfile, 0)
	if r != 0 {
		return fmt.Errorf("%s can't be disconnected: %v", path, syscall.Errno(r))
	}
	return nil
}

// FreeLetters lists the drive letters from D: to Z: that no drive uses, Z: first (Windows maps from the end).
func FreeLetters() []string {
	used, _ := windows.GetLogicalDrives()
	var out []string
	for i := 25; i >= 3; i-- {
		if used&(1<<uint(i)) == 0 {
			out = append(out, string(rune('A'+i))+":")
		}
	}
	return out
}
