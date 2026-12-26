package netbrowse

// Finding Windows PCs. They don't announce their shares with Bonjour, and the service Explorer finds them by
// (WS-Discovery) is often stopped, but a PC that shares files answers NetBIOS name queries (RFC 1002, UDP port 137).
// So the local network is asked, by broadcast, who is in the workgroup; each computer that answers is asked for its
// names, and one of them says whether it shares files; those are tried on the SMB port. Nothing is sent to an address that didn't answer, and only
// private networks are asked, never a VPN's point-to-point connection.

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	nbPort       = 137
	nbTypeName   = 0x20 // NB: who has this name?
	nbTypeStatus = 0x21 // NBSTAT: which names do you have?
	nbWorkgroup  = "WORKGROUP"

	nbRoundTime = 2500 * time.Millisecond // how long one search listens
	nbPause     = time.Minute             // between searches while watching
	nbMisses    = 3                       // a server is gone after this many searches without an answer (UDP gets lost)
	nbMaxGroups = 16                      // workgroups asked for, so made-up answers can't make the search grow
	nbMaxHosts  = 1024
)

// nbQuery is a NetBIOS question for a name with its type byte (suffix); "*" is any name.
func nbQuery(name string, suffix byte, typ uint16, broadcast bool) []byte {
	var raw [16]byte
	if name == "*" {
		raw[0] = '*'
	} else {
		copy(raw[:], "                ")
		copy(raw[:15], strings.ToUpper(name))
		raw[15] = suffix
	}
	b := []byte{0x6d, 0x63, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 32}
	if broadcast {
		b[2], b[3] = 0x01, 0x10
	}
	for _, c := range raw {
		b = append(b, 'A'+c>>4, 'A'+c&15)
	}
	b = append(b, 0)
	b = binary.BigEndian.AppendUint16(b, typ)
	return binary.BigEndian.AppendUint16(b, 1)
}

// nbAnswer takes the record type and its data out of a positive answer; ok is false for anything else.
func nbAnswer(p []byte) (typ uint16, data []byte, ok bool) {
	const head, name = 12, 34 // the header, then the name: a length, 32 letters, a 0
	if len(p) < head+name+10 || p[2]&0x80 == 0 || p[3]&0x0f != 0 || binary.BigEndian.Uint16(p[6:]) == 0 || p[head] != 32 || p[head+name-1] != 0 {
		return 0, nil, false
	}
	r := p[head+name:]
	n := int(binary.BigEndian.Uint16(r[8:]))
	if len(r) < 10+n {
		return 0, nil, false
	}
	return binary.BigEndian.Uint16(r), r[10 : 10+n], true
}

// nbNames reads the data of a status answer: the name the computer shares files under ("" when it shares none) and
// the workgroups it is in.
func nbNames(data []byte) (server string, shares bool, groups []string) {
	if len(data) == 0 {
		return "", false, nil
	}
	n := int(data[0])
	for data = data[1:]; n > 0 && len(data) >= 18; n, data = n-1, data[18:] {
		name, suffix, group := nbText(data[:15]), data[15], data[16]&0x80 != 0
		switch {
		case suffix == 0x20 && !group && !shares:
			server, shares = name, true
		case suffix == 0 && group && name != "":
			groups = append(groups, name)
		}
	}
	return server, shares, groups
}

// nbText is a padded name as text; "" when it has characters outside plain ASCII (their code page isn't known).
func nbText(b []byte) string {
	s := strings.TrimRight(string(b), " \x00")
	for _, c := range []byte(s) {
		if c < 0x20 || c > 0x7e {
			return ""
		}
	}
	return s
}

// nbNetworks lists the private IPv4 networks this computer is on (not point-to-point ones), and its own addresses.
func nbNetworks() (nets []netip.Prefix, own map[netip.Addr]bool) {
	own = map[netip.Addr]bool{}
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, own
	}
	for _, i := range ifs {
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			p, err := netip.ParsePrefix(a.String())
			if err != nil || !p.Addr().Is4() {
				continue
			}
			own[p.Addr()] = true
			if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagBroadcast == 0 || i.Flags&net.FlagPointToPoint != 0 {
				continue
			}
			if (p.Addr().IsPrivate() || p.Addr().IsLinkLocalUnicast()) && p.Bits() < 31 {
				nets = append(nets, p.Masked())
			}
		}
	}
	return nets, own
}

// nbBroadcast is a network's broadcast address.
func nbBroadcast(p netip.Prefix) netip.Addr {
	a := p.Masked().Addr().As4()
	v := binary.BigEndian.Uint32(a[:]) | uint32(uint64(1)<<(32-p.Bits())-1)
	binary.BigEndian.PutUint32(a[:], v)
	return netip.AddrFrom4(a)
}

// nbSearch asks the local networks once for computers that share files. ok is false when it could not ask.
func nbSearch(ctx context.Context) (list []Server, ok bool) {
	nets, own := nbNetworks()
	if len(nets) == 0 {
		return nil, false
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return nil, false
	}
	defer conn.Close()
	var to []netip.AddrPort
	seen := map[netip.Addr]bool{}
	for _, p := range nets {
		if b := nbBroadcast(p); !seen[b] {
			seen[b] = true
			to = append(to, netip.AddrPortFrom(b, nbPort))
		}
	}
	list, ok = nbRound(ctx, conn, to, nbRoundTime, func(a netip.AddrPort) bool {
		if own[a.Addr()] || a.Port() != nbPort {
			return false
		}
		for _, p := range nets {
			if p.Contains(a.Addr()) {
				return true
			}
		}
		return false
	})
	return nbOpen(ctx, list, "445"), ok
}

// nbOpen keeps the servers that take SMB connections: printers and routers often claim to share files, but don't. Each
// is only connected to and let go again; nothing is sent.
func nbOpen(ctx context.Context, list []Server, port string) []Server {
	open := make([]bool, len(list))
	var wg sync.WaitGroup
	for i, s := range list {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d := net.Dialer{Timeout: time.Second}
			if c, err := d.DialContext(ctx, "tcp4", net.JoinHostPort(s.Host, port)); err == nil {
				c.Close()
				open[i] = true
			}
		}()
	}
	wg.Wait()
	var out []Server
	for i, s := range list {
		if open[i] {
			out = append(out, s)
		}
	}
	return out
}

// nbRound broadcasts the questions to the addresses in to and collects answers for d. accept says whose answers count.
func nbRound(ctx context.Context, conn *net.UDPConn, to []netip.AddrPort, d time.Duration, accept func(netip.AddrPort) bool) ([]Server, bool) {
	sent := false
	groups := map[string]bool{nbWorkgroup: true}
	hosts := map[netip.AddrPort]bool{} // who answered; true once their names are known
	found := map[string]netip.Addr{}
	askGroup := func(g string) {
		for _, a := range to {
			if _, err := conn.WriteToUDPAddrPort(nbQuery(g, 0, nbTypeName, true), a); err == nil {
				sent = true
			}
		}
	}
	askNames := func(a netip.AddrPort) { conn.WriteToUDPAddrPort(nbQuery("*", 0, nbTypeStatus, false), a) }
	askAll := func() {
		for g := range groups {
			askGroup(g)
		}
		askGroup("*") // Samba (a NAS) answers this in any workgroup
		for a, known := range hosts {
			if !known {
				askNames(a)
			}
		}
	}
	end := time.Now().Add(d)
	again := []time.Time{time.Now().Add(d / 5), time.Now().Add(d / 2)} // packets get lost: everything is asked three times
	askAll()
	buf := make([]byte, 4096)
	for ctx.Err() == nil && time.Now().Before(end) {
		if len(again) > 0 && !time.Now().Before(again[0]) {
			again = again[1:]
			askAll()
		}
		conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond)) // short, to see ctx end and the next asking come
		n, from, err := conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			if ne, isNet := err.(net.Error); !isNet || !ne.Timeout() {
				time.Sleep(20 * time.Millisecond) // (Windows reports a closed port at the other end as an error here)
			}
			continue
		}
		from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
		if !accept(from) {
			continue
		}
		typ, data, ok := nbAnswer(buf[:n])
		if !ok {
			continue
		}
		if _, met := hosts[from]; !met {
			if len(hosts) >= nbMaxHosts {
				continue
			}
			hosts[from] = false
			if typ != nbTypeStatus {
				askNames(from)
			}
		}
		if typ != nbTypeStatus || hosts[from] {
			continue
		}
		hosts[from] = true
		name, shares, in := nbNames(data)
		for _, g := range in {
			if !groups[g] && len(groups) < nbMaxGroups {
				groups[g] = true
				askGroup(g)
			}
		}
		if !shares {
			continue
		}
		if name == "" {
			name = from.Addr().String()
		}
		if a, dup := found[name]; !dup || from.Addr().Less(a) { // (a computer on two networks: always the same address)
			found[name] = from.Addr()
		}
	}
	var list []Server
	for name, a := range found {
		// the address, not the name: macOS and Linux often can't look up a NetBIOS name
		list = append(list, Server{Name: name, Host: a.String(), Kind: "smb", Source: "netbios"})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list, sent
}

// nbWatch searches every pause until ctx ends and reports what appears and goes away.
func nbWatch(ctx context.Context, pause time.Duration, search func(context.Context) ([]Server, bool), emit func(Event)) {
	have := map[string]Server{}
	missed := map[string]int{}
	keepRunning(ctx, pause, func(ctx context.Context) {
		list, ok := search(ctx)
		if ctx.Err() != nil {
			return
		}
		now := map[string]bool{}
		for _, s := range list {
			k := winKey(s)
			now[k] = true
			missed[k] = 0
			if have[k] != s {
				have[k] = s
				emit(Event{Server: s})
			}
		}
		if !ok {
			return // it couldn't ask, so silence says nothing
		}
		for k, s := range have {
			if now[k] {
				continue
			}
			if missed[k]++; missed[k] >= nbMisses {
				delete(have, k)
				delete(missed, k)
				emit(Event{Gone: true, Server: s})
			}
		}
	})
}

// joined puts the PCs found by NetBIOS next to what the system's own tool finds. A computer that both know is shown
// once, as the system's tool has it.
type joined struct {
	mu     sync.Mutex
	emit   func(Event)
	system map[string]Server
	pcs    map[string]Server
	note   string // why the system's tool finds nothing
	told   string // the note last reported
}

func newJoined(emit func(Event)) *joined {
	return &joined{emit: emit, system: map[string]Server{}, pcs: map[string]Server{}}
}

// sameComputer says whether the system's server s is the computer with the NetBIOS name of pc: by its name, or by the
// first part of its host name, which NetBIOS cuts to 15 letters ("Peter-MacBook-Air.local", "PETER-MACBOOK-A").
func sameComputer(s, pc Server) bool {
	if s.Kind != pc.Kind {
		return false
	}
	if strings.EqualFold(s.Name, pc.Name) || s.Host == pc.Host {
		return true
	}
	host, _, _ := strings.Cut(s.Host, ".")
	if len(host) > 15 {
		host = host[:15]
	}
	return host != "" && strings.EqualFold(host, pc.Name)
}

// hidden: the system's tool has this computer too (j.mu is held).
func (j *joined) hidden(pc Server) bool {
	for _, s := range j.system {
		if sameComputer(s, pc) {
			return true
		}
	}
	return false
}

// fromSystem takes an event of the system's tool.
func (j *joined) fromSystem(ev Event) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if ev.IsNote {
		j.note = ev.Note
		j.tell()
		return
	}
	k := winKey(ev.Server)
	shown := map[string]bool{}
	for pk, pc := range j.pcs {
		shown[pk] = !j.hidden(pc)
	}
	if ev.Gone {
		delete(j.system, k)
	} else {
		j.system[k] = ev.Server
	}
	j.emit(ev)
	for pk, pc := range j.pcs {
		switch hidden := j.hidden(pc); {
		case hidden && shown[pk] && pk != k: // (under the same name, the event above has replaced it)
			j.emit(Event{Gone: true, Server: pc})
		case !hidden && !shown[pk]:
			j.emit(Event{Server: pc})
		}
	}
}

// fromNetBIOS takes an event of nbWatch.
func (j *joined) fromNetBIOS(ev Event) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if ev.Gone {
		delete(j.pcs, winKey(ev.Server))
	} else {
		j.pcs[winKey(ev.Server)] = ev.Server
	}
	if !j.hidden(ev.Server) {
		j.emit(ev)
	}
	j.tell()
}

// tell reports the note when it changed; with PCs found there is nothing to explain (j.mu is held).
func (j *joined) tell() {
	note := j.note
	if len(j.pcs) > 0 {
		note = ""
	}
	if note != j.told {
		j.told = note
		j.emit(Event{IsNote: true, Note: note})
	}
}

// addPCs adds the PCs to a one-time search's list, without the ones it has already.
func addPCs(list, pcs []Server) []Server {
	out := list
	for _, pc := range pcs {
		have := false
		for _, s := range list {
			have = have || sameComputer(s, pc)
		}
		if !have {
			out = append(out, pc)
		}
	}
	return out
}
