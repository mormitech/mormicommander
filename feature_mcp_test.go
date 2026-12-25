package main

import (
	"context"
	"os"
	"strings"
	"testing"

	"mormicommander/internal/update"
)

func TestMCPServerForOtherPrograms(t *testing.T) {
	t.Setenv("MORMICOMMANDER_CONFIG_DIR", t.TempDir())
	opt := aiOptions{MCPServer: true} // port 0: any free one
	x, ev := testAI(t, aiOptions{})
	x.options = func() aiOptions { return opt }
	ev.reply = func(id int, call aiToolCall) { x.ToolReply(id, `{"text":"page ran `+call.Name+`"}`) }
	bridge := mcpBridge(mcpDir())
	call := func(name string) (string, bool) { return bridge.Call(context.Background(), 0, name, map[string]any{}) }

	// Nothing runs before the page gave its tools: the bridge has get_version only, and says why.
	x.syncMCPServer()
	if x.MCPServerInfo().Running || len(bridge.Tools()) != 1 {
		t.Fatal("the server started without tools")
	}
	if s, bad := call("get_version"); bad || !strings.Contains(s, `"running":false`) || !strings.Contains(s, version()) {
		t.Errorf("get_version without the app: %q", s)
	}
	if s, bad := call("get_state"); !bad || !strings.Contains(s, "not running") {
		t.Errorf("get_state without the app: %q", s)
	}

	x.SetTools([]AITool{{Name: "get_state"}})
	info := x.MCPServerInfo()
	if !info.Running || info.Port == 0 || len(info.Token) < 32 || len(info.URLs) == 0 {
		t.Fatalf("info %+v", info)
	}
	if st, err := os.Stat(mcpFile(mcpDir(), os.Getpid())); err != nil || (os.PathSeparator == '/' && st.Mode().Perm() != 0o600) {
		t.Errorf("endpoint file: %v %v", st, err)
	}
	if n := len(bridge.Tools()); n != 3 {
		t.Errorf("%d tools, want get_version, check_for_updates and get_state", n)
	}
	if s, bad := call("get_version"); bad || !strings.Contains(s, `"running":true`) {
		t.Errorf("get_version: %q", s)
	}
	if s, bad := call("get_state"); bad || s != "page ran get_state" {
		t.Errorf("get_state: %q", s)
	}

	oldLatest, oldFeature := updateLatest, updateFeature
	defer func() { updateLatest, updateFeature = oldLatest, oldFeature }()
	updateLatest = func(context.Context) (update.Release, error) {
		return update.Release{Tag: "v999.0.0", Page: "PAGE"}, nil
	}
	updateFeature = &Updater{app: x.app}
	if s, bad := call("check_for_updates"); bad || !strings.Contains(s, `"latest":"999.0.0"`) || !strings.Contains(s, `"updateAvailable":true`) {
		t.Errorf("check_for_updates: %q", s)
	}

	// The key stays over a restart of the server, and a new one replaces it.
	opt.MCPServer = false
	x.syncMCPServer()
	if _, err := os.Stat(mcpFile(mcpDir(), os.Getpid())); err == nil || x.MCPServerInfo().Running {
		t.Error("switched off, but still there")
	}
	opt.MCPServer = true
	x.syncMCPServer()
	if x.MCPServerInfo().Token != info.Token {
		t.Error("the key changed")
	}
	if n, err := x.MCPNewKey(); err != nil || !n.Running || n.Token == info.Token {
		t.Errorf("new key: %+v %v", n, err)
	}
	if _, bad := call("get_state"); bad {
		t.Error("the bridge does not follow the new key")
	}
	x.shutdown()
	x.syncMCPServer()
	if x.MCPServerInfo().Running {
		t.Error("started again after the end")
	}
}
