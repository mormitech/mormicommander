package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"0.16.1", "0.16.0", true},
		{"0.17.0", "0.16.12", true},
		{"0.16.10", "0.16.9", true},
		{"v1.0.0", "0.99.99", true},
		{"0.16.0", "0.16.0", false},
		{"0.16.0", "0.16.1", false},
		{"0.16", "0.16.0", false},
		{"0.16.0.1", "0.16.0", true},
		{"1.0.0-beta", "0.16.0", true},
		{"dev", "0.16.0", false},
		{"0.16.0", "dev", true},
	} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestPackageName(t *testing.T) {
	if got := PackageName("darwin", "1.2.3", false); got != "mormicommander-1.2.3-macos-universal.zip" {
		t.Error(got)
	}
	if got := PackageName("windows", "1.2.3", false); got != "mormicommander-setup-1.2.3-windows-x64.exe" {
		t.Error(got)
	}
	if got := PackageName("linux", "1.2.3", true); got != "mormicommander-1.2.3-linux-x64-gtk3.tar.gz" {
		t.Error(got)
	}
	if got := PackageName("plan9", "1.2.3", false); got != "" {
		t.Error(got)
	}
}

func TestParseSums(t *testing.T) {
	h := strings.Repeat("ab", 32)
	m, err := parseSums(strings.NewReader(h + "  a.zip\n" + strings.ToUpper(h) + " *b.exe\nnonsense\nzz  c\n"))
	if err != nil {
		t.Fatal(err)
	}
	if m["a.zip"] != h || m["b.exe"] != h || len(m) != 2 {
		t.Errorf("%v", m)
	}
	if _, err := parseSums(strings.NewReader("nothing here\n")); err == nil {
		t.Error("an empty list was accepted")
	}
}

func TestGetOnlyReleaseAddresses(t *testing.T) {
	for _, u := range []string{"https://example.com/x", "https://api.github.com/repos/other/repo/releases/latest",
		"https://github.com/other/repo/releases/download/v1/x.zip", "http://api.github.com/repos/" + Repo + "/releases/latest"} {
		if _, err := get(context.Background(), u); err == nil || !strings.Contains(err.Error(), "not a release address") {
			t.Errorf("get(%s) = %v", u, err)
		}
	}
}

// A local server stands in for GitHub: the release list, SHA256SUMS.txt and one package.
func TestLatestSumsDownload(t *testing.T) {
	pkg := []byte(strings.Repeat("package bytes ", 5000))
	sum := sha256.Sum256(pkg)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/repos/" + Repo + "/releases/latest":
			dl := srv.URL + "/dl/v9.9.9/"
			w.Write([]byte(`{"tag_name":"v9.9.9","html_url":"https://github.com/x","body":"notes","assets":[` +
				`{"name":"SHA256SUMS.txt","browser_download_url":"` + dl + `SHA256SUMS.txt","size":1},` +
				`{"name":"p.zip","browser_download_url":"` + dl + `p.zip","size":70000},` +
				`{"name":"bad.zip","browser_download_url":"` + dl + `p.zip","size":70000}]}`))
		case "/dl/v9.9.9/SHA256SUMS.txt":
			w.Write([]byte(hex.EncodeToString(sum[:]) + "  p.zip\n" + strings.Repeat("0", 64) + "  bad.zip\n"))
		case "/dl/v9.9.9/p.zip":
			w.Write(pkg)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	oldAPI, oldDL := apiBase, dlBase
	apiBase, dlBase = srv.URL+"/api", srv.URL+"/dl/"
	defer func() { apiBase, dlBase = oldAPI, oldDL }()

	ctx := context.Background()
	rel, err := Latest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rel.Version() != "9.9.9" || rel.Notes != "notes" {
		t.Fatalf("%+v", rel)
	}
	sums, err := Sums(ctx, rel)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	a, _ := rel.Asset("p.zip")
	var last int64
	if err := Download(ctx, a, sums["p.zip"], filepath.Join(dir, "p.zip"), func(d, _ int64) { last = d }); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "p.zip")); string(got) != string(pkg) || last != int64(len(pkg)) {
		t.Errorf("download: %d bytes, progress %d", len(got), last)
	}
	bad, _ := rel.Asset("bad.zip")
	if err := Download(ctx, bad, sums["bad.zip"], filepath.Join(dir, "bad.zip"), nil); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Errorf("a damaged download was accepted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "bad.zip")); err == nil {
		t.Error("the damaged download was left behind")
	}
}
