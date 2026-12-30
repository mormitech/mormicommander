//go:build !windows

package plainfile

import "io/fs"

// (elsewhere ModeIrregular really is something else than a file)
const reparseFiles = false

func dirAttr(fs.FileInfo) bool { return false }
