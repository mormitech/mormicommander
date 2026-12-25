package netbrowse

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeTool puts a shell script named name first on the PATH.
func fakeTool(t *testing.T, name, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the tool is a shell script")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// watchUntilGone runs a watch until the server named "Last" goes away, and returns the names that went away.
func watchUntilGone(t *testing.T, watch func(context.Context, func(Event)) string) (gone []string, found map[string]string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	evs := make(chan Event, 100)
	done := make(chan struct{})
	go func() { watch(ctx, func(ev Event) { evs <- ev }); close(done) }()
	defer func() { cancel(); <-done }()
	found = map[string]string{}
	for {
		select {
		case ev := <-evs:
			if !ev.Gone {
				found[ev.Server.Name] = ev.Server.Host
				continue
			}
			gone = append(gone, ev.Server.Name)
			if ev.Server.Name == "Last" {
				return gone, found
			}
		case <-ctx.Done():
			t.Fatalf("Last never went away; gone %q, found %v", gone, found)
		}
	}
}

func TestParseDNSSDBrowseTwoConnections(t *testing.T) {
	both := `19:20:01.456  Add        3   7 local.               _smb._tcp.           My NAS
19:20:01.457  Add        2  15 local.               _smb._tcp.           My NAS
19:20:02.000  Rmv        0  15 local.               _smb._tcp.           My NAS
`
	if got := ParseDNSSDBrowse(both); !reflect.DeepEqual(got, []string{"My NAS"}) {
		t.Errorf("still on one connection: %q", got)
	}
	if got := ParseDNSSDBrowse(both + "19:20:03.000  Rmv        0   7 local.               _smb._tcp.           My NAS\n"); got != nil {
		t.Errorf("gone on both: %q", got)
	}
}

// A server that goes away on one connection stays while the other still has it.
func TestWatchDNSSDTwoConnections(t *testing.T) {
	fakeTool(t, "dns-sd", `
if [ "$1" = -L ]; then echo "19:20:02.100  $2._smb._tcp.local. can be reached at host.local.:445 (interface 4)"; exec sleep 30; fi
[ "$2" = _smb._tcp ] || exec sleep 30
l() { echo "19:20:01.456  $1        2  $2 local.               _smb._tcp.           $3"; }
l Add 7 NAS; l Add 15 NAS; l Add 7 Last
sleep 1
l Rmv 15 NAS; l Rmv 7 Last
exec sleep 30
`)
	gone, found := watchUntilGone(t, watchDNSSD)
	if !reflect.DeepEqual(gone, []string{"Last"}) {
		t.Errorf("gone = %q", gone)
	}
	// the lookups never end by themselves, and were answered before the removals a second later
	if found["NAS"] != "host.local" || found["Last"] != "host.local" {
		t.Errorf("found = %v", found)
	}
}

func TestWatchAvahiTwoConnections(t *testing.T) {
	fakeTool(t, "avahi-browse", `
[ "$2" = _smb._tcp ] || exec sleep 30
echo '+;eth0;IPv4;NAS;_smb._tcp;local'
echo '+;eth0;IPv6;NAS;_smb._tcp;local'
echo '+;eth0;IPv4;Last;_smb._tcp;local'
echo '=;eth0;IPv4;NAS;_smb._tcp;local;nas.local;192.168.1.5;445;""'
echo '-;eth0;IPv6;NAS;_smb._tcp;local'
echo '-;eth0;IPv4;Last;_smb._tcp;local'
exec sleep 30
`)
	gone, found := watchUntilGone(t, watchAvahi)
	if !reflect.DeepEqual(gone, []string{"Last"}) || found["NAS"] != "nas.local" {
		t.Errorf("gone = %q, found = %v", gone, found)
	}
}

func TestLookupDNSSD(t *testing.T) {
	fakeTool(t, "dns-sd", `
[ "$2" = Silent ] || echo "19:20:02.100  $2._smb._tcp.local. can be reached at my-nas.local.:4455 (interface 4)"
exec sleep 30
`)
	start := time.Now()
	host, port := lookupDNSSD(context.Background(), 15*time.Second, "My NAS", "_smb._tcp")
	if host != "my-nas.local" || port != 4455 {
		t.Errorf("lookup = %q %d", host, port)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("the answer was held back for %v", d)
	}
	if host, _ := lookupDNSSD(context.Background(), 200*time.Millisecond, "Silent", "_smb._tcp"); strings.TrimSpace(host) != "" {
		t.Errorf("no answer gave %q", host)
	}
}
