//go:build !darwin && !windows

package cloudfile

// Linux and the BSDs have no sync state a program can read.
func inCloud(string) bool    { return false }
func itemState(string) State { return None }
