package main

// The MCP server for other programs (docs/mcp.md): with Options > AI > "MCP server" on (the default), AI programs on
// this computer and the local network (Claude Code, Claude Desktop, any MCP client) can use the tools the built-in AI has: the panels, the
// selection, Find files, the reviewed commands and options (frontend/src/features/aitools-allow.js: nothing that
// deletes, moves, renames or overwrites, no programs, no shell), and two of its own, get_version and check_for_updates.
//
// There are two ways in. The running app serves http://<address>:<port>/mcp on the port of the options (a free one when
// that is taken, as by a second copy), to callers with a local network address only, and every request needs the key
// (internal/ai.guardLAN). The key is random, made once, and kept in mcp/token in the settings folder, readable by the
// user only; Configuration > AI settings shows it and can make a new one. On this computer a client may instead start
// `mormicommander --mcp`, which opens no window: it speaks MCP on its standard input and output and passes the calls on
// to the running app, which it finds, key included, through mcp/<pid>.json. That works also when the app is started
// after the client (it is told that the tool list changed). Several copies of the app each have their own file; the
// one started last gets the calls.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"mormicommander/internal/ai"
)

const mcpInstructions = "Tools of mormiCommander, a two-panel file manager the user has open. They act on what the user sees: " +
	"get_state first tells what the panels show. Nothing here can delete, move, rename or overwrite files or run programs."

const mcpNotRunning = "mormiCommander is not running, or its MCP server is off. Ask the user to start mormiCommander and turn on " +
	"\"MCP server\" in Configuration > Options > AI."

// mcpOwnTools are the tools answered in Go; the rest are the page's (frontend/src/core/aitools.js).
var mcpOwnTools = []ai.Tool{
	{Name: "get_version", Description: "Tells mormiCommander's version, the platform, and whether the app is running and can be used."},
	{Name: "check_for_updates", Description: "Asks GitHub for the latest mormiCommander release (Help > Check for updates) and answers the running " +
		"version, the latest one, whether it is newer, its web page and its notes. It only looks: the user installs an update from the Help menu."},
}

func mcpVersionText(running bool) string {
	b, _ := json.Marshal(map[string]any{"name": "mormiCommander", "version": version(), "platform": runtime.GOOS, "running": running})
	return string(b)
}

// ---- in the app: the listener ----

// mcpServer is the running listener.
type mcpServer struct {
	srv  *http.Server
	file string
	port int // the port it has
	want int // the port the options asked for
}

// mcpEndpoint is what mcp/<pid>.json holds.
type mcpEndpoint struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
	PID   int    `json:"pid"`
}

// mcpDir is the folder of the endpoint files ("" when there is no settings folder).
func mcpDir() string {
	if d := configDir(); d != "" {
		return filepath.Join(d, "mcp")
	}
	return ""
}

// aiSettingsChanged starts or stops the MCP server after the options changed.
func aiSettingsChanged() {
	if aiFeature != nil {
		aiFeature.syncMCPServer()
	}
}

// syncMCPServer makes the MCP server run exactly while the option is on (and the page has given its tools).
func (x *AI) syncMCPServer() {
	x.extMu.Lock()
	defer x.extMu.Unlock()
	opt := x.options()
	want := !x.closed && opt.MCPServer && len(x.toolList()) > 0 && x.app.mock == nil // (a demo run serves nobody)
	if x.ext != nil && x.ext.want != opt.MCPPort {
		x.ext.close()
		x.ext = nil
	}
	switch {
	case want && x.ext == nil:
		m, err := x.startMCPServer(opt.MCPPort)
		if err != nil {
			fmt.Fprintln(os.Stderr, "mormicommander: MCP server:", err)
			return
		}
		x.ext = m
	case !want && x.ext != nil:
		x.ext.close()
		x.ext = nil
	}
}

// closeMCPServer stops it for good, when the app ends.
func (x *AI) closeMCPServer() {
	x.extMu.Lock()
	defer x.extMu.Unlock()
	x.closed = true
	if x.ext != nil {
		x.ext.close()
		x.ext = nil
	}
}

// mcpListen opens the port on every network of this computer (IPv4), or a free one when it is taken.
func mcpListen(port int) (net.Listener, error) {
	ln, err := net.Listen("tcp4", fmt.Sprintf("0.0.0.0:%d", port))
	if err != nil && port != 0 {
		ln, err = net.Listen("tcp4", "0.0.0.0:0")
	}
	return ln, err
}

// mcpToken reads the key from the settings folder; with renew, or when there is none, it makes a new one.
func mcpToken(dir string, renew bool) (string, error) {
	f := filepath.Join(dir, "token")
	if !renew {
		if b, err := os.ReadFile(f); err == nil && len(strings.TrimSpace(string(b))) >= 32 {
			return strings.TrimSpace(string(b)), nil
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	t := newToken()
	return t, writePrivateFile(f, []byte(t+"\n"))
}

// MCPInfo is what AI settings shows about the MCP server.
type MCPInfo struct {
	Running bool     `json:"running"`
	Port    int      `json:"port"`
	Token   string   `json:"token"`
	URLs    []string `json:"urls"` // one per local network address of this computer
}

// MCPServerInfo tells whether the MCP server runs, its addresses on the local network and its key.
func (x *AI) MCPServerInfo() MCPInfo {
	x.extMu.Lock()
	defer x.extMu.Unlock()
	if x.ext == nil {
		return MCPInfo{}
	}
	info := MCPInfo{Running: true, Port: x.ext.port}
	info.Token, _ = mcpToken(mcpDir(), false)
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			info.URLs = append(info.URLs, fmt.Sprintf("http://%s:%d/mcp", n.IP, info.Port))
		}
	}
	if len(info.URLs) == 0 { // (no network now)
		info.URLs = []string{fmt.Sprintf("http://127.0.0.1:%d/mcp", info.Port)}
	}
	return info
}

// MCPNewKey replaces the MCP server's key, so programs that have the old one are locked out.
func (x *AI) MCPNewKey() (MCPInfo, error) {
	x.extMu.Lock()
	_, err := mcpToken(mcpDir(), true)
	if err == nil && x.ext != nil {
		x.ext.close()
		x.ext = nil
	}
	x.extMu.Unlock()
	if err != nil {
		return MCPInfo{}, fmt.Errorf("The new key could not be saved: %v", err)
	}
	x.syncMCPServer()
	return x.MCPServerInfo(), nil
}

func (x *AI) startMCPServer(port int) (*mcpServer, error) {
	dir := mcpDir()
	if dir == "" {
		return nil, errors.New("there is no settings folder")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	for _, e := range mcpEndpoints(dir) { // files left by a copy that did not end properly
		if c, err := mcpDial(e.Port); err != nil {
			os.Remove(mcpFile(dir, e.PID))
		} else {
			c.Close()
		}
	}
	token, err := mcpToken(dir, false)
	if err != nil {
		return nil, err
	}
	ln, err := mcpListen(port)
	if err != nil {
		return nil, err
	}
	e := mcpEndpoint{Port: ln.Addr().(*net.TCPAddr).Port, Token: token, PID: os.Getpid()}
	s := &ai.Server{Name: "mormicommander", Version: version(), Instructions: mcpInstructions, Token: e.Token, LAN: true, Tools: x.mcpTools, Call: x.mcpCall}
	m := &mcpServer{srv: &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}, file: mcpFile(dir, e.PID), port: e.Port, want: port}
	b, _ := json.Marshal(e)
	if err := writePrivateFile(m.file, b); err != nil {
		ln.Close()
		return nil, err
	}
	go m.srv.Serve(ln)
	return m, nil
}

func (m *mcpServer) close() {
	m.srv.Close()
	os.Remove(m.file)
}

// mcpTools is the tool list for other programs: the two tools answered here, then the page's.
func (x *AI) mcpTools() []ai.Tool {
	return append(append([]ai.Tool(nil), mcpOwnTools...), x.toolList()...)
}

// mcpCall runs one tool for another program.
func (x *AI) mcpCall(ctx context.Context, _ int, name string, args map[string]any) (string, bool) {
	switch name {
	case "get_version":
		return mcpVersionText(true), false
	case "check_for_updates":
		if updateFeature == nil {
			return "The update check is not available.", true
		}
		info, err := updateFeature.Check()
		if err != nil {
			return fmt.Sprintf("The update check failed: %v", err), true
		}
		b, _ := json.Marshal(map[string]any{"current": info.Current, "latest": info.Latest, "updateAvailable": info.Newer, "page": info.Page, "notes": info.Notes})
		return string(b), false
	}
	return x.callTool(ctx, 0, name, args)
}

// ---- mormicommander --mcp: the bridge a client starts ----

func mcpFile(dir string, pid int) string { return filepath.Join(dir, fmt.Sprintf("%d.json", pid)) }

// mcpEndpoints reads the endpoint files, the newest first.
func mcpEndpoints(dir string) []mcpEndpoint {
	type found struct {
		e  mcpEndpoint
		at time.Time
	}
	var list []found
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, f := range files {
		st, err := os.Stat(f)
		if err != nil {
			continue
		}
		b, err := os.ReadFile(f)
		var e mcpEndpoint
		if err != nil || json.Unmarshal(b, &e) != nil || e.Port <= 0 || e.Token == "" || f != mcpFile(dir, e.PID) {
			continue
		}
		list = append(list, found{e, st.ModTime()})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].at.After(list[j].at) })
	out := make([]mcpEndpoint, len(list))
	for i, f := range list {
		out[i] = f.e
	}
	return out
}

func mcpDial(port int) (net.Conn, error) {
	return net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 700*time.Millisecond)
}

// errMCPNotRunning: no running app took the request.
var errMCPNotRunning = errors.New(mcpNotRunning)

// mcpRemote sends one JSON-RPC request to the running app and reads its result into result. A copy that does not take
// the connection is passed over; once one has taken it, the request is not sent to another (it may have been run).
func mcpRemote(ctx context.Context, dir, method string, params, result any) error {
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		return err
	}
	for _, e := range mcpEndpoints(dir) {
		conn, err := mcpDial(e.Port)
		if err != nil {
			continue
		}
		// (every request has this one connection, made to 127.0.0.1 above; no proxy, no other address)
		tr := &http.Transport{DisableKeepAlives: true, DialContext: func(context.Context, string, string) (net.Conn, error) { return conn, nil }}
		req := (&http.Request{Method: http.MethodPost, URL: &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", e.Port), Path: "/mcp"},
			Header: http.Header{"Authorization": {"Bearer " + e.Token}, "Content-Type": {"application/json"}},
			Body:   io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body))}).WithContext(ctx)
		resp, err := tr.RoundTrip(req)
		if err != nil {
			conn.Close()
			return fmt.Errorf("mormiCommander did not answer: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound {
			continue // another program has the port of a copy that did not end properly
		}
		var r struct {
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
			return fmt.Errorf("mormiCommander's answer could not be read: %w", err)
		}
		if r.Error != nil {
			return errors.New(r.Error.Message)
		}
		return json.Unmarshal(r.Result, result)
	}
	return errMCPNotRunning
}

// mcpBridge is the server on standard input and output. While no app is running it offers get_version only, which then
// says so.
func mcpBridge(dir string) *ai.Server {
	return &ai.Server{Name: "mormicommander", Version: version(), Instructions: mcpInstructions, ListChanged: true,
		Tools: func() []ai.Tool {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var r struct {
				Tools []ai.Tool `json:"tools"`
			}
			if mcpRemote(ctx, dir, "tools/list", map[string]any{}, &r) != nil {
				return mcpOwnTools[:1]
			}
			return r.Tools
		},
		Call: func(ctx context.Context, _ int, name string, args map[string]any) (string, bool) {
			var r struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
				IsError bool `json:"isError"`
			}
			err := mcpRemote(ctx, dir, "tools/call", map[string]any{"name": name, "arguments": args}, &r)
			if errors.Is(err, errMCPNotRunning) && name == "get_version" {
				return mcpVersionText(false), false
			}
			if err != nil {
				return err.Error(), true
			}
			var text []string
			for _, c := range r.Content {
				text = append(text, c.Text)
			}
			return strings.Join(text, "\n"), r.IsError
		},
	}
}

// runMCPBridge is `mormicommander --mcp`: it ends when the client closes its side.
func runMCPBridge(in io.Reader, out io.Writer) {
	if err := mcpBridge(mcpDir()).ServeStdio(context.Background(), in, out, 3*time.Second); err != nil {
		fmt.Fprintln(os.Stderr, "mormicommander: MCP:", err)
		os.Exit(1)
	}
}
