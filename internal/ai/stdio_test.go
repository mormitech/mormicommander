package ai

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestServeStdio(t *testing.T) {
	var more atomic.Bool
	started := make(chan struct{})
	s := &Server{Name: "m", Version: "1", Instructions: "Hi.", ListChanged: true,
		Tools: func() []Tool {
			if more.Load() {
				return []Tool{{Name: "a"}, {Name: "b"}}
			}
			return []Tool{{Name: "a"}}
		},
		Call: func(ctx context.Context, _ int, name string, _ map[string]any) (string, bool) {
			if name == "slow" {
				close(started)
				<-ctx.Done()
			}
			return "ran " + name, false
		}}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ended := make(chan error, 1)
	go func() { ended <- s.ServeStdio(context.Background(), inR, outW, 10*time.Millisecond) }()
	lines := bufio.NewScanner(outR)
	next := func() map[string]any {
		t.Helper()
		if !lines.Scan() {
			t.Fatal("no answer")
		}
		var m map[string]any
		if err := json.Unmarshal(lines.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	say := func(l string) { io.WriteString(inW, l+"\n") }

	say(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	r := next()["result"].(map[string]any)
	if r["instructions"] != "Hi." || r["capabilities"].(map[string]any)["tools"].(map[string]any)["listChanged"] != true {
		t.Errorf("initialize: %v", r)
	}
	say(`{"jsonrpc":"2.0","method":"notifications/initialized"}`) // no answer
	say(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if m := next(); m["id"] != float64(2) || len(m["result"].(map[string]any)["tools"].([]any)) != 1 {
		t.Errorf("tools/list: %v", m)
	}
	more.Store(true)
	if m := next(); m["method"] != "notifications/tools/list_changed" {
		t.Errorf("want list_changed, got %v", m)
	}
	// A slow call holds nothing up, and a cancelled one gets no answer.
	say(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"slow"}}`)
	<-started
	say(`{"jsonrpc":"2.0","id":4,"method":"ping"}`)
	if m := next(); m["id"] != float64(4) {
		t.Errorf("ping: %v", m)
	}
	say(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":3}}`)
	say(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"x"}}`)
	if m := next(); m["id"] != float64(5) || !strings.Contains(lines.Text(), "ran x") {
		t.Errorf("call: %v", m)
	}
	say(`nonsense`)
	if m := next(); m["error"] == nil {
		t.Errorf("nonsense: %v", m)
	}
	inW.Close()
	if err := <-ended; err != nil {
		t.Error(err)
	}
}

func TestGuardLAN(t *testing.T) {
	h := (&Server{Token: "secret", LAN: true}).Handler()
	for _, c := range []struct {
		from, token, origin string
		want                int
	}{
		{"192.168.1.20:5000", "secret", "", 200}, {"10.0.0.9:1", "secret", "", 200}, {"127.0.0.1:1", "secret", "", 200},
		{"192.168.1.20:5000", "wrong", "", 401}, {"192.168.1.20:5000", "", "", 401},
		{"8.8.8.8:5000", "secret", "", 403}, {"192.168.1.20:5000", "secret", "http://evil.example", 403},
	} {
		r := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
		r.RemoteAddr, r.Host = c.from, "my-mac.local:47600"
		if c.token != "" {
			r.Header.Set("Authorization", "Bearer "+c.token)
		}
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%+v: %d", c, w.Code)
		}
	}
	// The runs' endpoint does not answer without a run.
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{}`))
	r.Host = "127.0.0.1"
	r.Header.Set("Authorization", "Bearer secret")
	(&Server{Token: "secret", HasRun: func(int) bool { return false }}).Handler().ServeHTTP(w, r)
	if w.Code != 404 {
		t.Errorf("no run: %d", w.Code)
	}
}
