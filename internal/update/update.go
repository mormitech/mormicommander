// Package update finds the newest mormiCommander release on GitHub and downloads its package for this computer
// (Help > Check for updates, F-454). It only goes online when the user chooses that command: the one network function
// is get in fetch.go, and privacy_test.go at the repository root follows every call of it back to that command.
//
// A release is the latest published (not draft, not pre-release) GitHub release of mormitech/mormicommander. Its
// packages are checked against the release's SHA256SUMS.txt before anything is installed.
package update

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// Repo is the GitHub repository the releases come from.
const Repo = "mormitech/mormicommander"

// Asset is one file of a release.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

// Release is a published release.
type Release struct {
	Tag    string  `json:"tag_name"`
	Notes  string  `json:"body"`
	Page   string  `json:"html_url"`
	Assets []Asset `json:"assets"`
}

// Version is the release's version without the leading "v" ("0.16.0").
func (r Release) Version() string { return strings.TrimPrefix(strings.TrimSpace(r.Tag), "v") }

// Asset finds a file of the release by name.
func (r Release) Asset(name string) (Asset, bool) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return Asset{}, false
}

// Latest reads the newest published release.
func Latest(ctx context.Context) (Release, error) {
	var r Release
	body, err := get(ctx, apiBase+"/repos/"+Repo+"/releases/latest")
	if err != nil {
		return r, err
	}
	defer body.Close()
	if err := json.NewDecoder(io.LimitReader(body, 4<<20)).Decode(&r); err != nil {
		return r, fmt.Errorf("could not read the release list: %w", err)
	}
	if r.Version() == "" {
		return r, errors.New("the release list has no version")
	}
	return r, nil
}

// Newer says whether version a is later than version b ("0.16.1" > "0.16.0", "0.17.0" > "0.16.12"). Parts that are not
// numbers count as 0; a version that cannot be read at all ("dev") is never newer, and anything is newer than it.
func Newer(a, b string) bool {
	pa, oka := parts(a)
	pb, okb := parts(b)
	if !oka {
		return false
	}
	if !okb {
		return true
	}
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// parts splits "v1.2.3" (or "1.2.3-beta") into its numbers; false when the first part is no number.
func parts(v string) ([]int, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+ "); i >= 0 {
		v = v[:i]
	}
	var out []int
	for i, s := range strings.Split(v, ".") {
		n, err := strconv.Atoi(s)
		if err != nil {
			if i == 0 {
				return nil, false
			}
			n = 0
		}
		out = append(out, n)
	}
	return out, len(out) > 0
}

// Sums reads the release's SHA256SUMS.txt: file name → lowercase hex SHA-256.
func Sums(ctx context.Context, r Release) (map[string]string, error) {
	a, ok := r.Asset("SHA256SUMS.txt")
	if !ok {
		return nil, errors.New("the release has no SHA256SUMS.txt to check the download against")
	}
	body, err := get(ctx, a.URL)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	return parseSums(io.LimitReader(body, 1<<20))
}

// parseSums reads lines of "<hex>  <name>" (sha256sum's format; a "*" before the name marks binary mode).
func parseSums(r io.Reader) (map[string]string, error) {
	out := map[string]string{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) != 2 || len(f[0]) != 64 {
			continue
		}
		if _, err := hex.DecodeString(f[0]); err != nil {
			continue
		}
		out[strings.TrimPrefix(f[1], "*")] = strings.ToLower(f[0])
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, errors.New("SHA256SUMS.txt lists no files")
	}
	return out, nil
}

// Download saves an asset to the file dst and checks it against the SHA-256 sum (lowercase hex). progress, when not
// nil, is called now and then with the bytes so far and the size (0 when unknown). A download whose sum does not match
// is removed and answers an error.
func Download(ctx context.Context, a Asset, sum, dst string, progress func(done, total int64)) (err error) {
	if len(sum) != 64 {
		return fmt.Errorf("no checksum for %s", a.Name)
	}
	body, err := get(ctx, a.URL)
	if err != nil {
		return err
	}
	defer body.Close()
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(dst)
		}
	}()
	h := sha256.New()
	w := io.MultiWriter(f, h)
	buf := make([]byte, 256<<10)
	var done int64
	for {
		n, rerr := body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return werr
			}
			done += int64(n)
			if progress != nil {
				progress(done, a.Size)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return fmt.Errorf("download of %s stopped: %w", a.Name, rerr)
		}
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != strings.ToLower(sum) {
		return fmt.Errorf("the download of %s is damaged (checksum does not match)", a.Name)
	}
	return nil
}

// PackageName is the release file for a system and version: the macOS zip, the Windows installer or the Linux
// tar.gz ("" for other systems). gtk3 picks the Linux build for older WebKitGTK.
func PackageName(goos, version string, gtk3 bool) string {
	switch goos {
	case "darwin":
		return "mormicommander-" + version + "-macos-universal.zip"
	case "windows":
		return "mormicommander-setup-" + version + "-windows-x64.exe"
	case "linux":
		if gtk3 {
			return "mormicommander-" + version + "-linux-x64-gtk3.tar.gz"
		}
		return "mormicommander-" + version + "-linux-x64.tar.gz"
	}
	return ""
}
