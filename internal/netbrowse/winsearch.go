package netbrowse

// Finding servers on Windows, two ways at once: Bonjour (bonjour_windows.go), which NAS boxes, Macs and Linux servers
// announce themselves with, and `net view`, the old network neighbourhood, which many Windows computers can't answer any
// more. This file is the part that doesn't need Windows, so it is tested everywhere.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// windowsKinds are the service types worth finding on Windows, which has no AFP client.
var windowsKinds = map[string]string{"_smb._tcp": "smb", "_nfs._tcp": "nfs"}

// dnsRecord is what is used of a DNS record: a PTR names an instance, an SRV has its host and port. A ttl of 0 is the
// goodbye of a server that goes away.
type dnsRecord struct {
	name string
	ttl  uint32
	ptr  string
	srv  string
	port int
}

// bonjourAPI is the system's Bonjour: browse hands over each answer for a service type until ctx ends, or returns why
// it can't; resolve gives an instance's host and port.
type bonjourAPI struct {
	browse  func(ctx context.Context, typ string, fn func([]dnsRecord)) error
	resolve func(ctx context.Context, instance string) (host string, port int)
}

// winSearch joins what the two ways find: a server that both know is one server, there as long as either has it.
type winSearch struct {
	mu                 sync.Mutex
	emit               func(Event)
	seen               sightings
	told               map[string]Server // what was last reported of each server: Windows repeats its answers
	bonjourErr, netErr error
	note               string
}

func winKey(s Server) string { return s.Kind + "\x00" + strings.ToLower(s.Name) }

func (w *winSearch) found(s Server) {
	w.mu.Lock()
	defer w.mu.Unlock()
	k := winKey(s)
	// `net view` has the name in capitals and no more to tell than Bonjour
	known := s.Source == "netbios" && len(w.seen[k]) > 0
	w.seen.add(k, s.Source)
	if !known && w.told[k] != s {
		w.told[k] = s
		w.emit(Event{Server: s})
	}
	w.tell()
}

func (w *winSearch) gone(s Server) {
	w.mu.Lock()
	defer w.mu.Unlock()
	k := winKey(s)
	if len(w.seen[k]) == 0 {
		return
	}
	if w.seen.remove(k, s.Source) {
		delete(w.told, k)
		w.emit(Event{Gone: true, Server: s})
	}
	w.tell()
}

// failed notes why one of the two ways can't search, nil when it can.
func (w *winSearch) failed(way *error, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	*way = err
	w.tell()
}

// tell reports a changed note (w.mu is held).
func (w *winSearch) tell() {
	note := windowsNote(len(w.seen), w.bonjourErr, w.netErr)
	if note != w.note {
		w.note = note
		w.emit(Event{IsNote: true, Note: note})
	}
}

// windowsNote is what to say about a search that failed; "" when it works, or found servers all the same.
func windowsNote(found int, bonjourErr, netErr error) string {
	switch {
	case found > 0 || bonjourErr == nil && netErr == nil:
		return ""
	case bonjourErr != nil && netErr != nil:
		return fmt.Sprintf("Windows can't search the network (Bonjour: %v; %v). Type a server instead, for example \\\\nas.", bonjourErr, netErr)
	case bonjourErr != nil:
		return fmt.Sprintf("No servers found, and only part of the search works (Bonjour: %v). Type a server instead, for example \\\\nas.", bonjourErr)
	}
	return fmt.Sprintf("No servers answered, and Windows can't list any (%v). Type a server instead, for example \\\\nas.", netErr)
}

// instanceName takes the server's name out of "My NAS._smb._tcp.local".
func instanceName(instance, typ string) string {
	instance = strings.TrimSuffix(instance, ".")
	suffix := "." + typ + ".local"
	if i := len(instance) - len(suffix); i > 0 && strings.EqualFold(instance[i:], suffix) {
		return instance[:i]
	}
	return ""
}

// bonjour searches with Bonjour until ctx ends.
func (w *winSearch) bonjour(ctx context.Context, api bonjourAPI) {
	var wg sync.WaitGroup
	for typ, kind := range windowsKinds {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := api.browse(ctx, typ, func(recs []dnsRecord) {
				for _, r := range recs {
					name := instanceName(r.ptr, typ)
					if name == "" {
						continue
					}
					s := Server{Name: name, Kind: kind, Source: "bonjour"}
					if r.ttl == 0 {
						w.gone(s)
						continue
					}
					for _, v := range recs { // most answers bring the host along
						if v.srv != "" && strings.EqualFold(strings.TrimSuffix(v.name, "."), strings.TrimSuffix(r.ptr, ".")) {
							s.Host, s.Port = strings.TrimSuffix(v.srv, "."), nonDefaultPort(kind, v.port)
						}
					}
					if s.Host != "" {
						w.found(s)
						continue
					}
					go func() {
						host, port := api.resolve(ctx, r.ptr)
						if host != "" && ctx.Err() == nil {
							s.Host, s.Port = strings.TrimSuffix(host, "."), nonDefaultPort(kind, port)
							w.found(s)
						}
					}()
				}
			})
			if err != nil && kind == "smb" {
				w.failed(&w.bonjourErr, err)
			}
		}()
	}
	wg.Wait()
}

// netView asks `net view` once, for at most d.
func netView(ctx context.Context, d time.Duration) ([]Server, error) {
	start := time.Now()
	text, err := runFor(ctx, d, "net", "view")
	list := ParseNetView(text)
	if err != nil {
		return list, fmt.Errorf("net view: %s", netViewError(text, err))
	}
	if len(list) == 0 && time.Since(start) >= d {
		return nil, errors.New("net view: no answer")
	}
	return list, nil
}

// netViewError is the first line `net view` printed ("System error 6118 has occurred."), or the error.
func netViewError(text string, err error) string {
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return strings.TrimSuffix(l, ".")
		}
	}
	return err.Error()
}

// watchWindows searches both ways until ctx ends; `net view` is asked again every minute. It fails slowly (20 seconds
// on a computer where it can't work), so it gets 40.
func watchWindows(ctx context.Context, api bonjourAPI, emit func(Event)) string {
	w := &winSearch{emit: emit, seen: sightings{}, told: map[string]Server{}}
	done := make(chan struct{})
	go func() { defer close(done); w.bonjour(ctx, api) }()
	have := map[string]Server{}
	keepRunning(ctx, time.Minute, func(ctx context.Context) {
		list, err := netView(ctx, 40*time.Second)
		if ctx.Err() != nil {
			return
		}
		now := map[string]Server{}
		for _, s := range list {
			now[winKey(s)] = s
			if _, ok := have[winKey(s)]; !ok {
				w.found(s)
			}
		}
		for k, s := range have {
			if _, ok := now[k]; !ok {
				w.gone(s)
			}
		}
		have = now
		w.failed(&w.netErr, err)
	})
	<-done
	return ""
}

// discoverWindows searches both ways for a few seconds.
func discoverWindows(ctx context.Context, api bonjourAPI) ([]Server, string) {
	found := map[string]Server{}
	w := &winSearch{seen: sightings{}, told: map[string]Server{}, emit: func(ev Event) {
		switch {
		case ev.IsNote:
		case ev.Gone:
			delete(found, winKey(ev.Server))
		default:
			found[winKey(ev.Server)] = ev.Server
		}
	}}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		ctx, cancel := context.WithTimeout(ctx, Discovery)
		defer cancel()
		w.bonjour(ctx, api)
	}()
	go func() {
		defer wg.Done()
		list, err := netView(ctx, Discovery+time.Second)
		for _, s := range list {
			w.found(s)
		}
		w.failed(&w.netErr, err)
	}()
	wg.Wait()
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []Server
	for _, s := range found {
		out = append(out, s)
	}
	return out, w.note
}
