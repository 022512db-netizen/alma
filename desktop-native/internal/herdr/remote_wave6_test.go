package herdr

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestRemoteClientWave6ProtocolParity(t *testing.T) {
	const code = "pair-wave6-secret"
	var (
		syncedCh    = make(chan struct{}, 2)
		hrackTotal  atomic.Int64
		streamedLen atomic.Int64
		etagHits    atomic.Int32
		bigText     = `{"type":"snapshot","payload":"` + strings.Repeat("hello-world-", 300) + `"}`
		gotWSMsg    = make(chan string, 1)
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		conn.SetReadLimit(16 << 20)
		ctx := r.Context()
		sess, err := rmtRespondOpts(ctx, conn, code, false, true)
		if err != nil {
			return
		}
		if !sess.binary || !sess.streamed || !sess.windowed || !sess.strict || !sess.compress {
			t.Errorf("expected all capabilities negotiated: %+v", sess)
			return
		}
		var wmu sync.Mutex
		send := func(f rmtFrame) {
			wmu.Lock()
			defer wmu.Unlock()
			_ = conn.Write(ctx, websocket.MessageBinary, sess.sealFrame(f))
		}
		send(rmtFrame{"t": "sync"})
		bodies := map[string]*bytes.Buffer{}
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			f, err := sess.openFrame(data)
			if err != nil {
				return
			}
			id := rmtStr(f["id"])
			switch f["t"] {
			case "synced":
				select {
				case syncedCh <- struct{}{}:
				default:
				}
			case "hrack":
				hrackTotal.Add(int64(rmtNum(f["n"])))
			case "hreq":
				path := rmtStr(f["path"])
				hdrs, _ := f["headers"].(map[string]any)
				if path == "/big-gz" {
					if rmtStr(hdrs["x-alma-gzip"]) != "1" {
						t.Errorf("missing x-alma-gzip header: %v", hdrs)
					}
					if rmtStr(hdrs["x-alma-etag"]) != "1" {
						t.Errorf("missing x-alma-etag header: %v", hdrs)
					}
					if rmtStr(hdrs["if-none-match"]) == `W/"abc123"` {
						etagHits.Add(1)
						send(rmtFrame{"t": "hres", "id": id, "status": 304, "headers": map[string]any{"etag": `W/"abc123"`}})
						send(rmtFrame{"t": "hend", "id": id})
						continue
					}
					raw := bytes.Repeat([]byte("compress-me-"), 8000) // ~96 KB
					var gz bytes.Buffer
					gw := gzip.NewWriter(&gz)
					_, _ = gw.Write(raw)
					_ = gw.Close()
					send(rmtFrame{"t": "hres", "id": id, "status": 200, "headers": map[string]any{
						"content-encoding": "gzip",
						"content-type":     "text/plain",
						"etag":             `W/"abc123"`,
					}})
					send(rmtFrame{"t": "hchunk", "id": id, "b": gz.Bytes()})
					send(rmtFrame{"t": "hend", "id": id})
				} else if path == "/upload" {
					if f["stream"] != true {
						t.Errorf("expected stream:true for >256KB body")
					}
					bodies[id] = new(bytes.Buffer)
				} else if path == "/window" {
					send(rmtFrame{"t": "hres", "id": id, "status": 200, "headers": map[string]any{}})
					chunk := bytes.Repeat([]byte("w"), 40<<10)
					send(rmtFrame{"t": "hchunk", "id": id, "b": chunk})
					send(rmtFrame{"t": "hchunk", "id": id, "b": chunk})
					send(rmtFrame{"t": "hend", "id": id})
				}
			case "hbody":
				if buf := bodies[id]; buf != nil {
					b, _ := f["b"].([]byte)
					buf.Write(b)
					send(rmtFrame{"t": "hack", "id": id, "n": len(b)})
				}
			case "hreqend":
				if buf := bodies[id]; buf != nil {
					streamedLen.Store(int64(buf.Len()))
					delete(bodies, id)
					send(rmtFrame{"t": "hres", "id": id, "status": 200, "headers": map[string]any{}})
					send(rmtFrame{"t": "hend", "id": id})
				}
			case "wopen":
				send(rmtFrame{"t": "wopened", "id": id})
				send(rmtFrame{"t": "wmsg", "id": id, "s": bigText})
			}
		}
	}))
	defer srv.Close()

	c := NewRemoteClient(RemoteClientOptions{ServerURL: srv.URL, Code: code, ConnectTimeout: 5 * time.Second})
	defer c.Close()
	ctx := context.Background()
	if err := c.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-syncedCh:
	case <-time.After(3 * time.Second):
		t.Fatal("did not answer sync with synced")
	}

	// 1) gzip + ETag cache populate
	res, err := c.Fetch(ctx, "GET", "/big-gz", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	body1, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || len(body1) != 96000 {
		t.Fatalf("gunzip body len=%d err=%v", len(body1), err)
	}
	if _, hasCE := res.Header["content-encoding"]; hasCE {
		t.Fatal("content-encoding should be stripped after gunzip")
	}

	// 2) ETag cache hit (responder returns 304, client surfaces 200 + cached body)
	res2, err := c.Fetch(ctx, "GET", "/big-gz", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	body2, _ := io.ReadAll(res2.Body)
	res2.Body.Close()
	if res2.Status != 200 || !bytes.Equal(body1, body2) || etagHits.Load() != 1 {
		t.Fatalf("etag hit failed: status=%d same=%v hits=%d", res2.Status, bytes.Equal(body1, body2), etagHits.Load())
	}

	// 3) Response window hrack accounting (>64KB)
	resW, err := c.Fetch(ctx, "GET", "/window", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(resW.Body)
	resW.Body.Close()
	deadline := time.Now().Add(3 * time.Second)
	for hrackTotal.Load() < 80<<10 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if hrackTotal.Load() < 80<<10 {
		t.Fatalf("expected hrack >= 80KB, got %d", hrackTotal.Load())
	}

	// 4) Streamed request body > 256 KB
	payload := bytes.Repeat([]byte("u"), 300<<10)
	resU, err := c.Fetch(ctx, "POST", "/upload", nil, payload)
	if err != nil {
		t.Fatal(err)
	}
	resU.Body.Close()
	if streamedLen.Load() != int64(len(payload)) {
		t.Fatalf("streamed len=%d want=%d", streamedLen.Load(), len(payload))
	}

	// 5) Compressed wmsg text over WebSocket
	ws := c.OpenWebSocket("/ws/herdr", RemoteSocketHandlers{
		OnMessage: func(text bool, data []byte) {
			if text {
				gotWSMsg <- string(data)
			}
		},
	})
	defer ws.Close(1000, "")
	select {
	case got := <-gotWSMsg:
		if got != bigText {
			t.Fatalf("wmsg mismatch: len %d vs %d", len(got), len(bigText))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for compressed wmsg")
	}
}
