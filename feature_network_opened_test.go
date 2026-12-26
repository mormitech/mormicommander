package main

import (
	"context"
	"errors"
	"testing"

	"mormicommander/internal/disk"
	"mormicommander/internal/netbrowse"
	"mormicommander/internal/vfs"
)

// A share the Network panel mounted only to show it is marked, also after a restart; one mounted by something else, or
// connected as a network drive, is not.
func TestOpenedShareHasNoButton(t *testing.T) {
	n, _, _ := fakeNetwork(t)
	ctx := context.Background()
	mounted := []disk.Volume{{Path: "/", Kind: "fixed"}, {Path: "/Volumes/music", Kind: "network"}}
	list := func() []disk.Volume { return mounted }
	opened := func(n *Network) (out []string) {
		for _, v := range n.markOpened(list) {
			if v.Opened {
				out = append(out, v.Path)
			}
		}
		return out
	}
	tg := netbrowse.Target{Kind: "smb", Host: "nas.local", Share: "media"}
	if _, err := n.mountOf(ctx, "network://NAS/media", tg, netbrowse.Creds{Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	mounted = append(mounted, disk.Volume{Path: "/Volumes/media", Kind: "network"})
	if got := opened(n); len(got) != 1 || got[0] != "/Volumes/media" {
		t.Fatalf("opened: %v", got)
	}
	if mounted[2].Opened {
		t.Fatal("markOpened changed the caller's list")
	}
	again := newNetwork(&App{})
	again.dir = n.dir
	if got := opened(again); len(got) != 1 {
		t.Fatalf("after a restart: %v", got)
	}
	// Net > Connect network drive asks for the drive
	if _, err := n.Map(ctx, NetRequest{Address: "smb://nas.local/media", User: "pat", Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	if got := opened(n); got != nil {
		t.Fatalf("connected as a drive: %v", got)
	}
	// unmounted, then mounted again by something else
	n.noteOpened("/Volumes/media")
	all := mounted
	mounted = mounted[:2]
	opened(n)
	mounted = all
	if got := opened(n); got != nil {
		t.Fatalf("mounted by something else: %v", got)
	}
}

// A share the server refuses is named, and the page is asked to sign in.
func TestRefusedShareAsksSignIn(t *testing.T) {
	n, _, _ := fakeNetwork(t)
	n.app.fs = vfs.Local{}
	n.mount = func(context.Context, netbrowse.Target, netbrowse.Creds, netbrowse.MountOptions) (netbrowse.Mounted, error) {
		return netbrowse.Mounted{}, netbrowse.ErrRefused
	}
	_, err := n.listNetwork(context.Background(), "smb://nas.local/media")
	var ask errNetAuth
	if !errors.As(err, &ask) || ask.Error() != "nas.local refused access to media." {
		t.Fatalf("refused share: %v", err)
	}
	r, err := n.Map(context.Background(), NetRequest{Address: "smb://nas.local/media"})
	if err != nil || !r.NeedAuth || !r.Refused {
		t.Fatalf("Map: %+v %v", r, err)
	}
}
