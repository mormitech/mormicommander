//go:build !windows

// Installing an update on macOS and Linux (feature_update.go): the new copy is unpacked next to the one it replaces (the
// same volume, so the swap is a rename), and a detached shell helper waits for the app to quit, swaps the two and starts
// the new copy.

package main

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
)

// updateHelper is the shell script that finishes an install: $1 the app's process, $2 what is replaced, $3 the new
// copy, $4 the staging folder (removed at the end), $5 the download folder (removed at the end),
// $6 "open" on macOS, "run" on Linux (anything else starts nothing: tests). It waits up to two minutes for the app to quit; the old copy is put back if the new one cannot be moved in.
const updateHelper = `pid=$1 old=$2 new=$3 stage=$4 tmp=$5 how=$6
i=0
while kill -0 "$pid" 2>/dev/null; do
  sleep 0.5; i=$((i+1))
  if [ $i -gt 240 ]; then rm -rf "$stage" "$tmp"; exit 1; fi
done
bak="$stage/previous"
if mv "$old" "$bak"; then
  mv "$new" "$old" || mv "$bak" "$old"
fi
if [ -e "$old" ]; then rm -rf "$stage"; fi
rm -rf "$tmp"
if [ "$how" = open ]; then open "$old"; elif [ "$how" = run ]; then nohup "$old" >/dev/null 2>&1 & fi
`

// installStaged unpacks the downloaded package file (in the download folder tmp) next to the target and starts the
// helper that finishes the install once the app has quit.
func installStaged(t installTarget, file, tmp string) error {
	stage, err := os.MkdirTemp(filepath.Dir(t.dest), ".mormicommander-update-")
	if err != nil {
		return err
	}
	var fresh, how string
	switch runtime.GOOS {
	case "darwin":
		cmd := exec.Command("ditto", "-x", "-k", file, stage)
		if out, err := cmd.CombinedOutput(); err != nil {
			os.RemoveAll(stage)
			return fmt.Errorf("could not unpack the update: %v %s", err, out)
		}
		fresh = filepath.Join(stage, "mormicommander.app")
		if fi, err := os.Stat(filepath.Join(fresh, "Contents", "Info.plist")); err != nil || fi.IsDir() {
			os.RemoveAll(stage)
			return errors.New("the update has no mormicommander.app")
		}
		exec.Command("xattr", "-dr", "com.apple.quarantine", fresh).Run() // (Go's download sets none; to be sure)
		how = "open"
	default:
		fresh = filepath.Join(stage, "mormicommander")
		if err := untarProgram(file, "mormicommander", fresh); err != nil {
			os.RemoveAll(stage)
			return err
		}
		how = "run"
	}
	cmd := exec.Command("/bin/sh", "-c", updateHelper, "mormicommander-update",
		strconv.Itoa(os.Getpid()), t.dest, fresh, stage, tmp, how)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	if err := cmd.Start(); err != nil {
		os.RemoveAll(stage)
		return err
	}
	go cmd.Wait() // (reaped if the app is still running when it ends)
	return nil
}

// untarProgram copies the file name from the top of a .tar.gz to dst, executable.
func untarProgram(file, name, dst string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("could not unpack the update: %w", err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return errors.New("the update has no " + name)
		}
		if err != nil {
			return fmt.Errorf("could not unpack the update: %w", err)
		}
		if h.Typeflag != tar.TypeReg || filepath.Clean(h.Name) != name {
			continue
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, io.LimitReader(tr, 1<<30)); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	}
}
