package netbrowse

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestInstanceName(t *testing.T) {
	for in, want := range map[string]string{
		"My NAS._smb._tcp.local": "My NAS", "v1.2 box._SMB._tcp.local.": "v1.2 box", "My NAS._nfs._tcp.local": "", "._smb._tcp.local": "", "": "",
	} {
		if got := instanceName(in, "_smb._tcp"); got != want {
			t.Errorf("instanceName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWindowsNote(t *testing.T) {
	b, n := errors.New("off"), errors.New("net view: System error 6118 has occurred")
	if windowsNote(0, nil, nil) != "" || windowsNote(1, b, n) != "" {
		t.Error("a note without a reason")
	}
	for _, c := range []struct{ b, n error }{{b, n}, {b, nil}, {nil, n}} {
		got := windowsNote(0, c.b, c.n)
		if (c.b != nil) != strings.Contains(got, "Bonjour: off") || (c.n != nil) != strings.Contains(got, "6118") || !strings.Contains(got, `\\nas`) {
			t.Errorf("note(%v, %v) = %q", c.b, c.n, got)
		}
	}
}

// next waits for the next event.
func next(t *testing.T, evs chan Event) Event {
	t.Helper()
	select {
	case ev := <-evs:
		return ev
	case <-time.After(15 * time.Second):
		t.Fatal("no event")
	}
	return Event{}
}

// A failing `net view` is told, and the note goes away when Bonjour finds a server.
func TestWatchWindowsNote(t *testing.T) {
	fakeTool(t, "net", "echo 'System error 6118 has occurred.'; echo; echo 'The list of servers for this workgroup is not currently available'; exit 2\n")
	answers := make(chan []dnsRecord)
	api := bonjourAPI{browse: func(ctx context.Context, typ string, fn func([]dnsRecord)) error {
		if typ != "_smb._tcp" {
			<-ctx.Done()
			return nil
		}
		for {
			select {
			case r := <-answers:
				fn(r)
			case <-ctx.Done():
				return nil
			}
		}
	}, resolve: func(_ context.Context, instance string) (string, int) {
		if instance != "Air._smb._tcp.local" {
			t.Errorf("resolve %q", instance)
		}
		return "air.local.", 4455
	}}
	ctx, cancel := context.WithCancel(context.Background())
	evs, done := make(chan Event, 20), make(chan struct{})
	go func() { defer close(done); watchWindows(ctx, api, func(ev Event) { evs <- ev }) }()
	defer func() { cancel(); <-done }()

	if ev := next(t, evs); !ev.IsNote || !strings.Contains(ev.Note, "System error 6118 has occurred") {
		t.Fatalf("failed search: %+v", ev)
	}
	ptr := dnsRecord{name: "_smb._tcp.local", ttl: 120, ptr: "My NAS._smb._tcp.local"}
	answers <- []dnsRecord{ptr, {name: "My NAS._smb._tcp.local", ttl: 120, srv: "nas.local", port: 445}}
	nas := Server{Name: "My NAS", Host: "nas.local", Kind: "smb", Source: "bonjour"}
	if ev := next(t, evs); ev != (Event{Server: nas}) {
		t.Fatalf("found: %+v", ev)
	}
	if ev := next(t, evs); ev != (Event{IsNote: true}) {
		t.Fatalf("the note stayed: %+v", ev)
	}
	answers <- []dnsRecord{{name: "_smb._tcp.local", ttl: 120, ptr: "Air._smb._tcp.local"}} // no host: it is asked for
	if ev := next(t, evs); ev.Server != (Server{Name: "Air", Host: "air.local", Port: 4455, Kind: "smb", Source: "bonjour"}) {
		t.Fatalf("resolved: %+v", ev)
	}
	ptr.ttl = 0
	answers <- []dnsRecord{ptr}
	if ev := next(t, evs); !ev.Gone || ev.Server.Name != "My NAS" {
		t.Fatalf("goodbye: %+v", ev)
	}
}

// A server that both ways know is one server, gone only when neither has it.
func TestWinSearchJoins(t *testing.T) {
	var evs []Event
	w := &winSearch{seen: sightings{}, told: map[string]Server{}, emit: func(ev Event) { evs = append(evs, ev) }}
	b := Server{Name: "DiskStation", Host: "DiskStation.local", Kind: "smb", Source: "bonjour"}
	n := Server{Name: "DISKSTATION", Host: "DISKSTATION", Kind: "smb", Source: "netbios"}
	w.gone(b) // never seen
	w.found(b)
	w.found(b) // repeated: nothing new
	w.found(n)
	w.gone(b)
	w.gone(n)
	w.found(b) // back again
	b.Host = "other.local"
	w.found(b) // moved
	first := (Server{Name: "DiskStation", Host: "DiskStation.local", Kind: "smb", Source: "bonjour"})
	if want := []Event{{Server: first}, {Gone: true, Server: n}, {Server: first}, {Server: b}}; !reflect.DeepEqual(evs, want) {
		t.Errorf("events = %+v", evs)
	}
}

func TestDiscoverWindows(t *testing.T) {
	fakeTool(t, "net", `printf '\\\\PC1   My PC\r\n'`+"\n")
	api := bonjourAPI{browse: func(context.Context, string, func([]dnsRecord)) error { return errors.New("off") }}
	got, note := discoverWindows(context.Background(), api)
	if len(got) != 1 || got[0].Host != "PC1" || note != "" {
		t.Errorf("found %+v, note %q", got, note)
	}
}
