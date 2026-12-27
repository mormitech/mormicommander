package cloudfile

// Windows keeps the state in the file's attributes and reparse tag, which the Cloud Files API (cldapi.dll, Windows 10
// 1709 and later) reads: OneDrive and other services that use it. Google Drive for desktop does not use it (it makes a
// drive of its own), so its files have no state there.

import (
	"syscall"
)

const (
	cfPlaceholder = 0x1 // CF_PLACEHOLDER_STATE_PLACEHOLDER
	cfSyncRoot    = 0x2 // CF_PLACEHOLDER_STATE_SYNC_ROOT
	cfInSync      = 0x8 // CF_PLACEHOLDER_STATE_IN_SYNC
	cfInvalid     = 0xffffffff
)

var procPlaceholderState = syscall.NewLazyDLL("cldapi.dll").NewProc("CfGetPlaceholderStateFromAttributeTag")

// look is an item's attributes and its placeholder state (0: an ordinary file).
func look(path string) (attrs, state uint32, ok bool) {
	if procPlaceholderState.Find() != nil {
		return 0, 0, false
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, false
	}
	var d syscall.Win32finddata
	h, err := syscall.FindFirstFile(p, &d)
	if err != nil {
		return 0, 0, false
	}
	syscall.FindClose(h)
	r, _, _ := procPlaceholderState.Call(uintptr(d.FileAttributes), uintptr(d.Reserved0))
	state = uint32(r)
	if state == cfInvalid {
		state = 0
	}
	return d.FileAttributes, state, true
}

func inCloud(dir string) bool {
	_, s, ok := look(dir)
	return ok && s&(cfPlaceholder|cfSyncRoot) != 0
}

func itemState(path string) State {
	attrs, s, ok := look(path)
	if !ok {
		return None
	}
	return classifyWindows(attrs, s)
}

func classifyWindows(attrs, s uint32) State {
	return classify(facts{
		dir:      attrs&syscall.FILE_ATTRIBUTE_DIRECTORY != 0,
		uploaded: s&cfPlaceholder != 0,
		// (a placeholder that is not in sync has changes on their way to the cloud)
		uploading: s&cfPlaceholder != 0 && s&cfInSync == 0,
		here:      attrs&placeholderMask == 0,
	})
}
