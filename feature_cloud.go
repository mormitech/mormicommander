package main

// Cloud placeholder awareness (board #30, F-873): iCloud Drive and OneDrive (and other File Provider / Cloud Files)
// files whose contents are only in the cloud. internal/cloudfile reads the system's own mark from the stat data a
// listing already has (macOS SF_DATALESS, Windows RECALL_ON_DATA_ACCESS / RECALL_ON_OPEN / OFFLINE), so knowing it
// never downloads anything. What this adds, mostly opt-in:
//   - the entry flag vfs.FlagCloud and the custom column field [=mc.cloud] ("online-only");
//   - the cloud state of the rows on screen (Cloud.States: only online, syncing, only here, synced, failed), which the
//     page draws as an icon after the name (Display.CloudMark, on by default). It comes from the system's own record
//     of synced folders (cloudfile.States), so it works for OneDrive, Google Drive, iCloud Drive and any other
//     service that uses it, as soon as its folder is on this computer; mormiCommander asks no server;
//   - Operation.CloudNoDownload (off by default): content search, duplicate search by content (find.Options.SkipCloud),
//     thumbnails and the media column fields (image size, EXIF date, audio tags) leave such files unread, so they
//     are not downloaded by the hundred. Folder sizes never read file contents, so they need no option.
// Opening or copying such a file is left to the system, which downloads it on the first read as before.

import (
	"path/filepath"
	"time"

	"mormicommander/internal/cloudfile"
	lst "mormicommander/internal/listing"
)

// Cloud is what the page calls for the cloud state of files (window.go.main.Cloud).
type Cloud struct{}

// CloudStates is the answer for one folder. In is false for a folder that no service syncs; Late when the service did
// not answer in time (the page asks again later).
type CloudStates struct {
	In      bool                       `json:"in"`
	Late    bool                       `json:"late"`
	Service string                     `json:"service"`
	States  map[string]cloudfile.State `json:"states"`
}

// cloudStateWait is how long a sync service may take to answer (it can hang while it starts or updates itself).
const cloudStateWait = 5 * time.Second

// States tells whether a folder is synced with a cloud and, if so, the state of the named items in it.
func (*Cloud) States(dir string, names []string) CloudStates {
	if !filepath.IsAbs(dir) {
		return CloudStates{}
	}
	got := make(chan CloudStates, 1)
	go func() {
		if !cloudfile.InCloud(dir) {
			got <- CloudStates{}
			return
		}
		got <- CloudStates{In: true, Service: cloudfile.Service(dir), States: cloudfile.States(dir, names)}
	}()
	select {
	case r := <-got:
		return r
	case <-time.After(cloudStateWait):
		return CloudStates{Late: true}
	}
}

func init() {
	registerFeature("cloud", func(a *App) []exposed { return []exposed{expose(&Cloud{})} })
	lst.RegisterField("mc", lst.Field{Name: "cloud", Kind: lst.KindText, Help: "\"online-only\" for an iCloud Drive / OneDrive file that is not downloaded",
		Get: func(it *lst.Item, _ string, _ *lst.Format) lst.Value {
			if it.IsUp() || it.Attr&lst.AttrCloud == 0 {
				return lst.TextValue("")
			}
			return lst.TextValue("online-only")
		}})
	lst.SkipCloudContent = cloudNoDownload
}

// cloudNoDownload reports whether Options > Operation asks not to download online-only cloud files for searches,
// thumbnails and column fields.
func cloudNoDownload() bool {
	s, ok := currentSettings()
	return ok && s.Operation.CloudNoDownload
}

// cloudKeepDownloaded drops the online-only cloud placeholders from paths when skip is on (thumbnails).
func cloudKeepDownloaded(paths []string, skip bool) []string {
	if !skip {
		return paths
	}
	out := paths[:0:0]
	for _, p := range paths {
		if !cloudfile.PathPlaceholder(p) {
			out = append(out, p)
		}
	}
	return out
}
