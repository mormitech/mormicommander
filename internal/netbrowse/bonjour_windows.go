package netbrowse

// Bonjour (mDNS) on Windows, through the system's own DNS service (dnsapi.dll, Windows 10 1809 and later). Windows does
// the network part, so mormiCommander opens no port and needs no firewall rule of its own.

import (
	"context"
	"fmt"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	dnsapi                      = windows.NewLazySystemDLL("dnsapi.dll")
	procDNSServiceBrowse        = dnsapi.NewProc("DnsServiceBrowse")
	procDNSServiceBrowseCancel  = dnsapi.NewProc("DnsServiceBrowseCancel")
	procDNSServiceResolve       = dnsapi.NewProc("DnsServiceResolve")
	procDNSServiceResolveCancel = dnsapi.NewProc("DnsServiceResolveCancel")
	procDNSServiceFreeInstance  = dnsapi.NewProc("DnsServiceFreeInstance")
)

const (
	dnsRequestPending = 9506 // DNS_REQUEST_PENDING: started, the answers go to the callback
	dnsFreeRecordList = 1    // DnsFreeRecordList
)

// dnsServiceRequest is DNS_SERVICE_BROWSE_REQUEST, and DNS_SERVICE_RESOLVE_REQUEST too (the same layout).
type dnsServiceRequest struct {
	Version        uint32
	InterfaceIndex uint32 // 0 = every network connection
	QueryName      *uint16
	Callback       uintptr
	Context        uintptr
}

// dnsServiceCancel is DNS_SERVICE_CANCEL.
type dnsServiceCancel struct{ reserved uintptr }

// dnsServiceInstance is the start of DNS_SERVICE_INSTANCE.
type dnsServiceInstance struct {
	InstanceName, HostName *uint16
	IP4, IP6               uintptr
	Port                   uint16
}

// dnsCalls are the running requests: Windows gets a number as its context, never a Go pointer, and an answer that
// comes after the cancel finds nothing here.
var dnsCalls = struct {
	sync.Mutex
	next    uintptr
	browse  map[uintptr]func([]dnsRecord)
	resolve map[uintptr]chan dnsHost
}{browse: map[uintptr]func([]dnsRecord){}, resolve: map[uintptr]chan dnsHost{}}

type dnsHost struct {
	host string
	port int
}

// The callbacks are made once: Go never frees one.
var (
	browseCallback = sync.OnceValue(func() uintptr {
		return syscall.NewCallback(func(status, id uintptr, list *windows.DNSRecord) uintptr {
			if list == nil {
				return 0
			}
			var recs []dnsRecord
			for r := list; r != nil; r = r.Next {
				rec := dnsRecord{name: windows.UTF16PtrToString(r.Name), ttl: r.Ttl}
				switch r.Type {
				case windows.DNS_TYPE_PTR:
					rec.ptr = windows.UTF16PtrToString((*windows.DNSPTRData)(unsafe.Pointer(&r.Data[0])).Host)
				case windows.DNS_TYPE_SRV:
					d := (*windows.DNSSRVData)(unsafe.Pointer(&r.Data[0]))
					rec.srv, rec.port = windows.UTF16PtrToString(d.Target), int(d.Port)
				default:
					continue
				}
				recs = append(recs, rec)
			}
			windows.DnsRecordListFree(list, dnsFreeRecordList)
			dnsCalls.Lock()
			fn := dnsCalls.browse[id]
			dnsCalls.Unlock()
			if fn != nil && uint32(status) == 0 {
				fn(recs)
			}
			return 0
		})
	})
	resolveCallback = sync.OnceValue(func() uintptr {
		return syscall.NewCallback(func(status, id uintptr, inst *dnsServiceInstance) uintptr {
			var h dnsHost
			if inst != nil {
				h = dnsHost{windows.UTF16PtrToString(inst.HostName), int(inst.Port)}
				procDNSServiceFreeInstance.Call(uintptr(unsafe.Pointer(inst)))
			}
			dnsCalls.Lock()
			ch := dnsCalls.resolve[id]
			delete(dnsCalls.resolve, id)
			dnsCalls.Unlock()
			if ch != nil {
				ch <- h // (buffered)
			}
			return 0
		})
	})
)

// browseBonjour hands the records of every answer for a service type to fn until ctx ends. It returns at once when
// Windows can't search.
func browseBonjour(ctx context.Context, typ string, fn func([]dnsRecord)) error {
	if err := procDNSServiceBrowse.Find(); err != nil {
		return fmt.Errorf("this Windows has no Bonjour search")
	}
	query, err := windows.UTF16PtrFromString(typ + ".local")
	if err != nil {
		return err
	}
	dnsCalls.Lock()
	dnsCalls.next++
	id := dnsCalls.next
	dnsCalls.browse[id] = fn
	dnsCalls.Unlock()
	defer func() {
		dnsCalls.Lock()
		delete(dnsCalls.browse, id)
		dnsCalls.Unlock()
	}()
	req := &dnsServiceRequest{Version: 1, QueryName: query, Callback: browseCallback(), Context: id}
	cancel := &dnsServiceCancel{}
	if r, _, _ := procDNSServiceBrowse.Call(uintptr(unsafe.Pointer(req)), uintptr(unsafe.Pointer(cancel))); r != dnsRequestPending {
		return syscall.Errno(r)
	}
	<-ctx.Done()
	procDNSServiceBrowseCancel.Call(uintptr(unsafe.Pointer(cancel)))
	return nil
}

// resolveBonjour asks for the host and port of an instance ("My NAS._smb._tcp.local"); host is "" without an answer.
func resolveBonjour(ctx context.Context, instance string) (host string, port int) {
	if procDNSServiceResolve.Find() != nil {
		return "", 0
	}
	query, err := windows.UTF16PtrFromString(instance)
	if err != nil {
		return "", 0
	}
	ch := make(chan dnsHost, 1)
	dnsCalls.Lock()
	dnsCalls.next++
	id := dnsCalls.next
	dnsCalls.resolve[id] = ch
	dnsCalls.Unlock()
	defer func() {
		dnsCalls.Lock()
		delete(dnsCalls.resolve, id)
		dnsCalls.Unlock()
	}()
	req := &dnsServiceRequest{Version: 1, QueryName: query, Callback: resolveCallback(), Context: id}
	cancel := &dnsServiceCancel{}
	if r, _, _ := procDNSServiceResolve.Call(uintptr(unsafe.Pointer(req)), uintptr(unsafe.Pointer(cancel))); r != dnsRequestPending {
		return "", 0
	}
	select {
	case h := <-ch:
		return h.host, h.port
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
	}
	procDNSServiceResolveCancel.Call(uintptr(unsafe.Pointer(cancel)))
	return "", 0
}
