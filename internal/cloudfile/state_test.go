package cloudfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestClassify(t *testing.T) {
	for _, c := range []struct {
		name string
		f    facts
		want State
	}{
		{"uploaded and here", facts{uploaded: true, here: true}, Synced},
		{"online only", facts{uploaded: true}, Online},
		{"uploading", facts{uploading: true, here: true}, Syncing},
		{"downloading", facts{uploaded: true, downloading: true}, Syncing},
		{"a newer version in the cloud", facts{uploaded: true, here: true, stale: true}, Syncing},
		{"not uploaded yet", facts{here: true}, Local},
		{"left out of the sync", facts{uploaded: true, here: true, excluded: true}, Local},
		{"upload failed", facts{failed: true, here: true, uploading: true}, Failed},
		{"a synced folder says nothing of its files", facts{dir: true, uploaded: true, here: true}, None},
		{"an online-only folder", facts{dir: true, uploaded: true}, Online},
	} {
		if got := classify(c.f); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestServiceOf(t *testing.T) {
	for dir, want := range map[string]string{
		"/Users/a/Library/CloudStorage/OneDrive-Mormitech/_files":  "OneDrive",
		"/Users/a/Library/CloudStorage/GoogleDrive-a@b.c/My Drive": "Google Drive",
		"/Users/a/Library/Mobile Documents/com~apple~CloudDocs":    "iCloud Drive",
		"/Users/a/Library/CloudStorage/Dropbox/x":                  "Dropbox",
		"C:/Users/a/OneDrive - Firm/x":                             "OneDrive",
		"/Users/a/Library/CloudStorage/SomethingElse-a":            "",
		"/Users/a/Boxes": "",
	} {
		if got := serviceOf(dir); got != want {
			t.Errorf("%s: %q, want %q", dir, got, want)
		}
	}
}

func TestOrdinaryFolderHasNoStates(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a"), nil, 0o644)
	if InCloud(dir) || len(States(dir, []string{"a", "missing"})) != 0 || len(States(dir, nil)) != 0 {
		t.Error("an ordinary folder counted as synced")
	}
}
