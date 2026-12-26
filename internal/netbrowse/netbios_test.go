package netbrowse

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"
)

type nbName struct {
	name   string
	suffix byte
	group  bool
}

// nbReply builds a computer's answer: to a name query (names nil), or its list of names.
func nbReply(names []nbName) []byte {
	typ, data := uint16(nbTypeName), []byte{0x80, 0, 192, 168, 1, 174}
	if names != nil {
		typ, data = nbTypeStatus, []byte{byte(len(names))}
		for _, n := range names {
			b := []byte(n.name + strings.Repeat(" ", 15-len(n.name)))
			b = append(b, n.suffix, 0x04, 0)
			if n.group {
				b[16] = 0x84
			}
			data = append(data, b...)
		}
		data = append(data, make([]byte, 46)...) // the statistics after the names
	}
	p := nbQuery("*", 0, typ, false)
	p[2], p[5], p[7] = 0x84, 0, 1
	p = append(p, 0, 0, 0, 0)
	p = binary.BigEndian.AppendUint16(p, uint16(len(data)))
	return append(p, data...)
}

var nagygep = []nbName{{"NAGYGEP", 0, false}, {"WORKGROUP", 0, true}, {"NAGYGEP", 0x20, false}}

func TestNBQuery(t *testing.T) {
	q := nbQuery("WORKGROUP", 0, nbTypeName, true)
	if len(q) != 50 || string(q[13:45]) != "FHEPFCELEHFCEPFFFACACACACACACAAA" || q[2] != 1 || q[3] != 0x10 || q[47] != nbTypeName {
		t.Errorf("query = %q", q)
	}
	if q := nbQuery("*", 0, nbTypeStatus, false); string(q[13:45]) != "CK"+strings.Repeat("A", 30) || q[3] != 0 {
		t.Errorf("any name = %q", q)
	}
}

func TestNBNames(t *testing.T) {
	typ, data, ok := nbAnswer(nbReply(nagygep))
	if !ok || typ != nbTypeStatus {
		t.Fatalf("answer = %x %v", typ, ok)
	}
	if name, shares, groups := nbNames(data); name != "NAGYGEP" || !shares || !reflect.DeepEqual(groups, []string{"WORKGROUP"}) {
		t.Errorf("names = %q %v %q", name, shares, groups)
	}
	_, data, _ = nbAnswer(nbReply([]nbName{{"PRINTER", 0, false}}))
	if _, shares, _ := nbNames(data); shares {
		t.Error("a computer without the file server name shares files")
	}
	_, data, _ = nbAnswer(nbReply([]nbName{{"G\x90P", 0x20, false}}))
	if name, shares, _ := nbNames(data); name != "" || !shares {
		t.Errorf("name in an unknown code page = %q %v", name, shares)
	}
}

// Whatever comes in from the network must not crash the search.
func TestNBAnswerBroken(t *testing.T) {
	good := nbReply(nagygep)
	for i := range good {
		if _, data, ok := nbAnswer(good[:i]); ok {
			t.Errorf("cut to %d bytes: accepted, %x", i, data)
		}
	}
	if _, _, ok := nbAnswer(append(nbQuery("*", 0, nbTypeName, true), make([]byte, 20)...)); ok {
		t.Error("a question taken for an answer")
	}
	nbNames([]byte{200, 'A'})
	nbNames(nil)
}

func TestNBBroadcast(t *testing.T) {
	for in, want := range map[string]string{"192.168.1.178/24": "192.168.1.255", "10.1.2.3/8": "10.255.255.255", "172.16.5.9/30": "172.16.5.11"} {
		if got := nbBroadcast(netip.MustParsePrefix(in)); got.String() != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

// One search against a made-up PC on this computer, whose first answer gets lost.
func TestNBRound(t *testing.T) {
	local := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}
	pc, err := net.ListenUDP("udp4", local)
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	go func() {
		buf := make([]byte, 1000)
		lost := false
		for {
			n, from, err := pc.ReadFromUDP(buf)
			if err != nil {
				return
			}
			switch typ := binary.BigEndian.Uint16(buf[n-4:]); {
			case typ == nbTypeStatus && !lost:
				lost = true
			case typ == nbTypeStatus:
				pc.WriteToUDP(nbReply(nagygep), from)
			case string(buf[13:45]) == string(nbQuery(nbWorkgroup, 0, nbTypeName, true)[13:45]):
				pc.WriteToUDP(nbReply(nil), from)
			}
		}
	}()
	conn, err := net.ListenUDP("udp4", local)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	to := []netip.AddrPort{pc.LocalAddr().(*net.UDPAddr).AddrPort()}
	list, ok := nbRound(context.Background(), conn, to, time.Second, func(netip.AddrPort) bool { return true })
	want := []Server{{Name: "NAGYGEP", Host: "127.0.0.1", Kind: "smb", Source: "netbios"}}
	if !ok || !reflect.DeepEqual(list, want) {
		t.Errorf("found %+v %v", list, ok)
	}
	if list, _ := nbRound(context.Background(), conn, to, 300*time.Millisecond, func(netip.AddrPort) bool { return false }); list != nil {
		t.Errorf("an answer from outside the local network counted: %+v", list)
	}
}

// A printer that claims to share files but takes no SMB connections is left out.
func TestNBOpen(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	list := []Server{{Name: "PC", Host: "127.0.0.1"}}
	if got := nbOpen(context.Background(), list, port); !reflect.DeepEqual(got, list) {
		t.Errorf("open: %+v", got)
	}
	l.Close()
	if got := nbOpen(context.Background(), list, port); got != nil {
		t.Errorf("closed: %+v", got)
	}
}

// A PC is gone only after several searches without an answer, and a search that couldn't ask says nothing.
func TestNBWatch(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pc := Server{Name: "PC", Host: "192.168.1.5", Kind: "smb", Source: "netbios"}
	rounds := []struct{ there, ok bool }{{true, true}, {false, true}, {false, true}, {true, true}, {false, false}, {false, false},
		{false, false}, {false, true}, {false, true}, {false, true}}
	i := 0
	var evs []Event
	goneAt := 0
	nbWatch(ctx, time.Millisecond, func(context.Context) ([]Server, bool) {
		if i == len(rounds) {
			cancel()
			return nil, false
		}
		r := rounds[i]
		i++
		if r.there {
			return []Server{pc}, true
		}
		return nil, r.ok
	}, func(ev Event) {
		evs = append(evs, ev)
		goneAt = i
	})
	if !reflect.DeepEqual(evs, []Event{{Server: pc}, {Gone: true, Server: pc}}) || goneAt != len(rounds) {
		t.Errorf("events %+v, last in round %d", evs, goneAt)
	}
}

// show plays events the way the Network panel does and returns what it lists.
type show map[string]Server

func (s show) emit(ev Event) {
	switch {
	case ev.IsNote:
		s["note"] = Server{Name: ev.Note}
	case ev.Gone:
		delete(s, winKey(ev.Server))
	default:
		s[winKey(ev.Server)] = ev.Server
	}
}

func (s show) hosts() map[string]string {
	m := map[string]string{}
	for k, v := range s {
		if k != "note" {
			m[v.Name] = v.Host
		}
	}
	return m
}

func TestJoined(t *testing.T) {
	nas := Server{Name: "DiskStation", Host: "DiskStation.local", Kind: "smb", Source: "bonjour"}
	mac := Server{Name: "Peter MacBook Air", Host: "Peter-MacBook-Air.local", Kind: "smb", Source: "bonjour"}
	nb := func(name, host string) Server { return Server{Name: name, Host: host, Kind: "smb", Source: "netbios"} }
	nasPC, macPC, pc := nb("DISKSTATION", "192.168.1.10"), nb("PETER-MACBOOK-A", "192.168.1.178"), nb("NAGYGEP", "192.168.1.174")
	want := map[string]string{"DiskStation": "DiskStation.local", "Peter MacBook Air": "Peter-MacBook-Air.local", "NAGYGEP": "192.168.1.174"}
	system := []Server{nas, mac}
	pcs := []Server{nasPC, macPC, pc}
	for _, systemFirst := range []bool{true, false} {
		s := show{}
		j := newJoined(s.emit)
		if systemFirst {
			for _, v := range system {
				j.fromSystem(Event{Server: v})
			}
		}
		for _, v := range pcs {
			j.fromNetBIOS(Event{Server: v})
		}
		if !systemFirst {
			for _, v := range system {
				j.fromSystem(Event{Server: v})
			}
		}
		if got := s.hosts(); !reflect.DeepEqual(got, want) {
			t.Errorf("system first %v: %v", systemFirst, got)
		}
		// what one way loses, the other still has
		j.fromSystem(Event{Gone: true, Server: nas})
		j.fromSystem(Event{Gone: true, Server: mac})
		if got := s.hosts(); got["DISKSTATION"] != "192.168.1.10" || got["PETER-MACBOOK-A"] != "192.168.1.178" || len(got) != 3 {
			t.Errorf("after Bonjour lost them: %v", got)
		}
		for _, v := range pcs {
			j.fromNetBIOS(Event{Gone: true, Server: v})
		}
		if got := s.hosts(); len(got) != 0 {
			t.Errorf("all gone: %v", got)
		}
	}
	if got := addPCs(system, pcs); !reflect.DeepEqual(got, []Server{nas, mac, pc}) {
		t.Errorf("one search: %+v", got)
	}
}

// Why the system's tool finds nothing is only worth saying while there is no PC either.
func TestJoinedNote(t *testing.T) {
	s := show{}
	j := newJoined(s.emit)
	pc := Server{Name: "PC", Host: "192.168.1.5", Kind: "smb", Source: "netbios"}
	j.fromSystem(Event{IsNote: true, Note: "missing"})
	if s["note"].Name != "missing" {
		t.Errorf("note = %q", s["note"].Name)
	}
	j.fromNetBIOS(Event{Server: pc})
	if s["note"].Name != "" {
		t.Errorf("with a PC found: %q", s["note"].Name)
	}
	j.fromNetBIOS(Event{Gone: true, Server: pc})
	if s["note"].Name != "missing" {
		t.Errorf("PC gone: %q", s["note"].Name)
	}
}
