package cloudfile

import (
	"path/filepath"
	"strings"
	"sync"
)

// State is what a sync service (OneDrive, Google Drive, iCloud Drive, Dropbox …) has done with one item of a synced
// folder, as the system itself tells it. It is looked up per item (States), because it is not in the stat data of a
// listing; asking never opens a file and never downloads anything.
type State string

const (
	None    State = ""        // not in a synced folder, or nothing worth showing (a synced folder's subfolder)
	Online  State = "online"  // only in the cloud: opening it downloads it
	Syncing State = "syncing" // being uploaded or downloaded
	Local   State = "local"   // only on this computer: not uploaded (yet), or left out of the sync
	Synced  State = "synced"  // on this computer and in the cloud
	Failed  State = "error"   // the service could not upload it
)

// stateWorkers is how many items are asked about at once: each answer comes from the sync service's own process and
// takes about a millisecond.
const stateWorkers = 8

// InCloud tells whether dir is (in) a folder a sync service keeps in step with its cloud. A link is followed: OneDrive's
// folder in the home folder is a link into ~/Library/CloudStorage on macOS, and the link itself is not synced.
func InCloud(dir string) bool {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return inCloud(dir)
}

// States is the state of the named items of a synced folder (items without a state are left out). In a folder that is
// not synced nothing has a state: Windows itself does not tell an ordinary file there from one not uploaded yet.
func States(dir string, names []string) map[string]State {
	out := make(map[string]State, len(names))
	if len(names) == 0 || !InCloud(dir) {
		return out
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	next := make(chan string)
	for range min(stateWorkers, len(names)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range next {
				if s := itemState(filepath.Join(dir, n)); s != None {
					mu.Lock()
					out[n] = s
					mu.Unlock()
				}
			}
		}()
	}
	for _, n := range names {
		next <- n
	}
	close(next)
	wg.Wait()
	return out
}

// Service is the name of the sync service a folder belongs to, for the tooltip ("" when the path does not tell). A link
// is followed, as in InCloud.
func Service(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return serviceOf(filepath.ToSlash(dir))
}

func serviceOf(dir string) string {
	if strings.Contains(dir+"/", "/Library/Mobile Documents/") {
		return "iCloud Drive"
	}
	rest := dir
	if _, after, ok := strings.Cut(dir, "/Library/CloudStorage/"); ok {
		rest = after
	}
	for _, part := range strings.Split(rest, "/") {
		for _, s := range []struct{ prefix, name string }{
			{"OneDrive", "OneDrive"}, {"GoogleDrive", "Google Drive"}, {"Google Drive", "Google Drive"},
			{"Dropbox", "Dropbox"}, {"Box", "Box"}, {"iCloudDrive", "iCloud Drive"},
		} {
			if part == s.name || strings.HasPrefix(part, s.prefix+"-") || strings.HasPrefix(part, s.prefix+" - ") || part == s.prefix {
				return s.name
			}
		}
	}
	return ""
}

// facts is what macOS tells about an item of a synced folder.
type facts struct {
	dir, uploaded, uploading, downloading, failed, excluded bool
	here                                                    bool // its contents are on this computer
	stale                                                   bool // they are, but the cloud has a newer version
}

// classify turns the system's facts into the one state that is shown.
func classify(f facts) State {
	switch {
	case f.failed:
		return Failed
	case f.uploading || f.downloading || f.stale:
		return Syncing
	case f.excluded || !f.uploaded:
		return Local
	case !f.here:
		return Online
	case f.dir:
		return None // (a folder's own state says nothing about the files in it, so it gets no tick)
	}
	return Synced
}
