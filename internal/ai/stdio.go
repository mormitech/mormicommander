package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"sync"
	"time"
)

// ServeStdio answers MCP requests in the stdio transport: one JSON-RPC message per line on in, one per line on out. It
// returns when in ends and the calls going on are answered. Requests run side by side, so a long search does not hold
// up a ping, and notifications/cancelled ends the call it names. With ListChanged set, the tool list is looked at every
// watch, and the client is told when it is not the one it was last given (the app was started or quit meanwhile).
func (s *Server) ServeStdio(ctx context.Context, in io.Reader, out io.Writer, watch time.Duration) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		outMu  sync.Mutex
		mu     sync.Mutex
		calls  = map[string]context.CancelFunc{} // by request id, as the client wrote it
		listed []byte                            // the tool list the client has, nil before it asked
		wg     sync.WaitGroup
	)
	writeLine := func(v any) {
		b, err := json.Marshal(v)
		if err != nil {
			return
		}
		outMu.Lock()
		defer outMu.Unlock()
		out.Write(append(b, '\n'))
	}
	if s.ListChanged && watch > 0 {
		go func() {
			t := time.NewTicker(watch)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
				mu.Lock()
				had := listed
				mu.Unlock()
				if had == nil {
					continue
				}
				now, _ := json.Marshal(s.toolList())
				mu.Lock()
				changed := !bytes.Equal(now, listed) && bytes.Equal(had, listed) // (not when the client just asked again)
				if changed {
					listed = now
				}
				mu.Unlock()
				if changed {
					writeLine(map[string]any{"jsonrpc": "2.0", "method": "notifications/tools/list_changed"})
				}
			}
		}()
	}

	br := bufio.NewReaderSize(in, 64*1024)
	for {
		line, err := br.ReadBytes('\n')
		if line = bytes.TrimSpace(line); len(line) > 0 {
			var req rpcRequest
			switch jerr := json.Unmarshal(line, &req); {
			case jerr != nil:
				writeLine(rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{codeParse, "not a JSON-RPC message: " + jerr.Error()}})
			case len(req.ID) == 0 || string(req.ID) == "null":
				if req.Method == "notifications/cancelled" {
					var p struct {
						RequestID json.RawMessage `json:"requestId"`
					}
					json.Unmarshal(req.Params, &p)
					mu.Lock()
					if stop := calls[string(p.RequestID)]; stop != nil {
						stop()
					}
					mu.Unlock()
				}
			case req.Method == "tools/call":
				id := string(req.ID)
				cctx, stop := context.WithCancel(ctx)
				mu.Lock()
				calls[id] = stop
				mu.Unlock()
				wg.Add(1)
				go func() {
					defer wg.Done()
					resp := s.answer(cctx, 0, req)
					cancelled := cctx.Err() != nil
					mu.Lock()
					delete(calls, id)
					mu.Unlock()
					stop()
					if !cancelled { // (a cancelled request gets no answer)
						writeLine(resp)
					}
				}()
			default:
				resp := s.answer(ctx, 0, req)
				if req.Method == "tools/list" {
					if m, ok := resp.Result.(map[string]any); ok {
						b, _ := json.Marshal(m["tools"])
						mu.Lock()
						listed = b
						mu.Unlock()
					}
				}
				writeLine(resp)
			}
		}
		if err != nil {
			wg.Wait()
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}
