package plainfile

import (
	"io/fs"
	"syscall"
)

const reparseFiles = true

// dirAttr says whether info has the folder attribute; true when that can't be told (then it is not taken for a file).
func dirAttr(info fs.FileInfo) bool {
	d, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return !ok || d.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY != 0
}
