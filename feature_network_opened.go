// Shares the Network panel connected only to show them. macOS and Linux have to mount a share before its files can be
// read, and a mounted share is a volume like any other, so opening one used to put a button on the drive bar that nobody
// asked for. The folders where such shares are mounted are kept in network-opened.json in the settings folder, as they
// stay mounted when the app ends, and the drive bar leaves them out (core/drivemerge.js). A share mounted by something
// else (Finder), or connected with Net > Connect network drive, keeps its button; one that is unmounted is forgotten.
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"

	"mormicommander/internal/config"
	"mormicommander/internal/disk"
)

func (n *Network) openedFile() string { return filepath.Join(n.dir(), "network-opened.json") }

// openedShares reads the list; the caller holds openMu.
func (n *Network) openedShares() []string {
	b, err := os.ReadFile(n.openedFile())
	if err != nil {
		return nil
	}
	var list []string
	if json.Unmarshal(b, &list) != nil {
		return nil
	}
	return list
}

func (n *Network) saveOpened(list []string) {
	b, err := json.Marshal(list)
	if err != nil || os.MkdirAll(n.dir(), 0o700) != nil {
		return
	}
	_ = config.WriteFileAtomic(n.openedFile(), b, 0o600) // (not saved: the share shows a button after the next start)
}

// noteOpened remembers a share the app mounted only to show it, also for "Disconnect network shares opened here on exit".
func (n *Network) noteOpened(path string) {
	n.mu.Lock()
	n.temps = append(n.temps, path)
	n.mu.Unlock()
	n.openMu.Lock()
	defer n.openMu.Unlock()
	if list := n.openedShares(); !slices.Contains(list, path) {
		n.saveOpened(append(list, path))
	}
}

func (n *Network) forgetOpened(paths ...string) {
	n.openMu.Lock()
	defer n.openMu.Unlock()
	list := n.openedShares()
	keep := slices.DeleteFunc(slices.Clone(list), func(p string) bool { return slices.Contains(paths, p) })
	if len(keep) != len(list) {
		n.saveOpened(keep)
	}
}

// markOpened lists the volumes with the ones in the list marked Opened, and forgets those that are not mounted any more.
// Only what was in the list before the volumes were read can be forgotten: a share may be mounted meanwhile.
func (n *Network) markOpened(volumes func() []disk.Volume) []disk.Volume {
	n.openMu.Lock()
	before := n.openedShares()
	n.openMu.Unlock()
	vols := volumes()
	if len(before) == 0 {
		return vols
	}
	vols = slices.Clone(vols)
	var gone []string
	for _, p := range before {
		i := slices.IndexFunc(vols, func(v disk.Volume) bool { return v.Path == p && v.Kind == "network" })
		if i < 0 {
			gone = append(gone, p)
			continue
		}
		vols[i].Opened = true
	}
	if gone != nil {
		n.forgetOpened(gone...)
	}
	return vols
}
