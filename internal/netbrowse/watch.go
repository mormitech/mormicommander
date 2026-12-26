package netbrowse

// Watching the network for servers, for the Network panel: the system's browse tool keeps running, and every server
// that appears or goes away is reported as it happens, so the panel fills gradually and stays current while the app
// runs. Discover (discover.go) is the one-shot form.

import (
	"bufio"
	"context"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Event is a server that appeared (Gone false) or went away. With IsNote it is about the search instead: Note says why
// it finds nothing, "" when that is over.
type Event struct {
	Gone   bool
	Server Server
	IsNote bool
	Note   string
}

// Watch reports servers until ctx ends, with this system's tool (one that stops is started again after a pause) and,
// for Windows PCs, NetBIOS (netbios.go). Why nothing can be found (a missing tool) comes as a note event.
func Watch(ctx context.Context, emit func(Event)) (note string) {
	j := newJoined(emit)
	done := make(chan struct{})
	go func() { defer close(done); nbWatch(ctx, nbPause, nbSearch, j.fromNetBIOS) }()
	if note := watch(ctx, j.fromSystem); note != "" {
		j.fromSystem(Event{IsNote: true, Note: note})
	}
	<-done
	return ""
}

// keepRunning runs start again and again until ctx ends, pausing between runs.
func keepRunning(ctx context.Context, pause time.Duration, start func(context.Context)) {
	for ctx.Err() == nil {
		start(ctx)
		select {
		case <-ctx.Done():
		case <-time.After(pause):
		}
	}
}

// sightings remembers on which network connections each server is announced. A computer on both cable and Wi-Fi hears
// every server twice, and one that goes away on one connection can still be there on the other.
type sightings map[string]map[string]bool

// add notes that name is announced on the connection via.
func (s sightings) add(name, via string) {
	if s[name] == nil {
		s[name] = map[string]bool{}
	}
	s[name][via] = true
}

// remove notes that name went away on the connection via; gone means that no connection has it any more.
func (s sightings) remove(name, via string) (gone bool) {
	delete(s[name], via)
	if len(s[name]) > 0 {
		return false
	}
	delete(s, name)
	return true
}

// lines runs a tool and hands each line it prints to fn, until it ends or ctx ends.
func lines(ctx context.Context, fn func(string), name string, args ...string) {
	cmd := exec.CommandContext(ctx, name, args...)
	hide(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if cmd.Start() != nil {
		return
	}
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		fn(sc.Text())
	}
	io.Copy(io.Discard, out)
	cmd.Wait()
}

// watchDNSSD keeps `dns-sd -B` running for every service type and resolves each instance as it appears (macOS).
func watchDNSSD(ctx context.Context, emit func(Event)) string {
	if _, err := exec.LookPath("dns-sd"); err != nil {
		return "dns-sd is missing, so servers can't be found; type a server instead."
	}
	var wg sync.WaitGroup
	for typ, kind := range serviceKinds {
		wg.Add(1)
		go func() {
			defer wg.Done()
			keepRunning(ctx, 10*time.Second, func(ctx context.Context) {
				var mu sync.Mutex // guards seen, and keeps a late lookup from bringing back a server that went away
				seen := sightings{}
				lines(ctx, func(l string) {
					a, ok := parseDNSSDLine(l)
					if !ok {
						return
					}
					name := a.name
					mu.Lock()
					defer mu.Unlock()
					if !a.add {
						if seen.remove(name, a.via) {
							emit(Event{Gone: true, Server: Server{Name: name, Kind: kind, Source: "bonjour"}})
						}
						return
					}
					seen.add(name, a.via)
					go func() {
						host, port := lookupDNSSD(ctx, 3*time.Second, name, typ)
						mu.Lock()
						defer mu.Unlock()
						if host != "" && len(seen[name]) > 0 {
							emit(Event{Server: Server{Name: name, Host: host, Port: nonDefaultPort(kind, port), Kind: kind, Source: "bonjour"}})
						}
					}()
				}, "dns-sd", "-B", typ, "local.")
			})
		}()
	}
	wg.Wait()
	return ""
}

// watchAvahi keeps `avahi-browse -pr` running for every service type (Linux): "=" lines are resolved servers, "-"
// lines servers that went away.
func watchAvahi(ctx context.Context, emit func(Event)) string {
	if _, err := exec.LookPath("avahi-browse"); err != nil {
		return "avahi-browse (package avahi-utils) is missing, so servers can't be found; type a server instead."
	}
	var wg sync.WaitGroup
	for typ, kind := range serviceKinds {
		wg.Add(1)
		go func() {
			defer wg.Done()
			keepRunning(ctx, 10*time.Second, func(ctx context.Context) {
				seen := sightings{}
				lines(ctx, func(l string) {
					// "+" and "-" lines come once per connection and IP version
					if f := strings.Split(l, ";"); len(f) >= 5 && (f[0] == "+" || f[0] == "-") {
						name, via := avahiUnescape(f[3]), f[1]+";"+f[2]
						if f[0] == "+" {
							seen.add(name, via)
						} else if seen.remove(name, via) {
							emit(Event{Gone: true, Server: Server{Name: name, Kind: kind, Source: "avahi"}})
						}
						return
					}
					for _, s := range ParseAvahi(l) {
						emit(Event{Server: s})
					}
				}, "avahi-browse", "-pr", typ)
			})
		}()
	}
	wg.Wait()
	return ""
}
