package plainfile

import (
	"io/fs"
	"syscall"
	"testing"
	"time"
)

type fakeInfo struct {
	mode  fs.FileMode
	attrs uint32
}

func (f fakeInfo) Name() string       { return "a.zip" }
func (f fakeInfo) Size() int64        { return 1 }
func (f fakeInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeInfo) Sys() any           { return &syscall.Win32FileAttributeData{FileAttributes: f.attrs} }

// What os.Stat gives for a file in OneDrive, and for a junction.
func TestReparsePoints(t *testing.T) {
	file := fakeInfo{fs.ModeIrregular | 0o666, syscall.FILE_ATTRIBUTE_REPARSE_POINT | syscall.FILE_ATTRIBUTE_ARCHIVE}
	if !Is(file) || !Plain(file).Mode().IsRegular() {
		t.Error("a file OneDrive manages is an ordinary file")
	}
	if Is(fakeInfo{fs.ModeIrregular | 0o666, syscall.FILE_ATTRIBUTE_REPARSE_POINT | syscall.FILE_ATTRIBUTE_DIRECTORY}) {
		t.Error("a junction is not a file")
	}
}
