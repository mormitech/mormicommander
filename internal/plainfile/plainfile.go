// Package plainfile answers one question: is this an ordinary file with contents, one that can be read, copied, packed
// or opened as an archive?
//
// fs.FileMode.IsRegular is not enough on Windows. Every file a sync service manages there (OneDrive Files On-Demand,
// also when its contents are on this computer) carries a reparse point, and Go gives a file with a reparse point it has
// no name for ModeIrregular. Asking IsRegular took a zip in OneDrive for something that can't be opened, and left such
// files out of copying and packing.
package plainfile

import "io/fs"

// Is says whether info describes an ordinary file. Folders, links, junctions, devices, pipes and sockets are not.
func Is(info fs.FileInfo) bool {
	return info != nil && is(info.Mode(), func() bool { return dirAttr(info) })
}

// is decides from the mode; dir tells whether the system marks the item as a folder (a junction is ModeIrregular
// without ModeDir, but has the folder attribute).
func is(m fs.FileMode, dir func() bool) bool {
	return m.IsRegular() || (reparseFiles && m.Type() == fs.ModeIrregular && !dir())
}

// Mode is info's mode, without ModeIrregular for an ordinary file: for code that writes the type down (a tar header).
func Mode(info fs.FileInfo) fs.FileMode {
	if m := info.Mode(); !Is(info) {
		return m
	} else {
		return m &^ fs.ModeIrregular
	}
}

// Plain is info with Mode as above.
func Plain(info fs.FileInfo) fs.FileInfo { return plain{info} }

type plain struct{ fs.FileInfo }

func (p plain) Mode() fs.FileMode { return Mode(p.FileInfo) }
