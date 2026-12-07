//go:build e2e

package herdr

// RemoteFakeHost is another computer's Alma for the app's e2e tests: the
// relay's (and host's) responder handshake, then every tunnelled request
// and socket forwarded to upstream, as the host's desktop does with its
// own server. Only built with -tags e2e.

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"

	"github.com/coder/websocket"
)

// RemoteFakeHost serves the relay at the returned origin (http://127.0.0.1:port).
// stop also drops the sockets open then, as a computer going away does.
func RemoteFakeHost(code, upstream string) (origin string, stop func()) {
	gone, leave := context.WithCancel(context.Background())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		conn.SetReadLimit(64 << 20)
		ctx, cancel := context.WithCancel(gone)
		defer cancel()
		defer conn.CloseNow()
		sess, err := rmtRespond(ctx, conn, code, false)
		if err != nil {
			return
		}
		var wmu sync.Mutex
		send := func(f rmtFrame) {
			wmu.Lock()
			defer wmu.Unlock()
			_ = conn.Write(ctx, websocket.MessageBinary, sess.sealFrame(f))
		}
		var (
			mu    sync.Mutex
			stops = map[string]context.CancelFunc{}
			socks = map[string]*websocket.Conn{}
		)
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			f, err := sess.openFrame(data)
			if errors.Is(err, errRmtReplayed) {
				continue
			}
			if err != nil {
				return
			}
			id := rmtStr(f["id"])
			switch f["t"] {
			case "hreq":
				rctx, rcancel := context.WithCancel(ctx)
				mu.Lock()
				stops[id] = rcancel
				mu.Unlock()
				go func() {
					defer rcancel()
					body, _ := f["b"].([]byte)
					req, err := http.NewRequestWithContext(rctx, rmtStr(f["method"]), upstream+rmtStr(f["path"]), bytes.NewReader(body))
					if err != nil {
						send(rmtFrame{"t": "herr", "id": id, "message": err.Error()})
						return
					}
					if h, ok := f["headers"].(map[string]any); ok {
						for k, v := range h {
							req.Header.Set(k, rmtStr(v))
						}
					}
					res, err := http.DefaultClient.Do(req)
					if err != nil {
						send(rmtFrame{"t": "herr", "id": id, "message": err.Error()})
						return
					}
					defer res.Body.Close()
					h := map[string]any{}
					for k, v := range res.Header {
						h[strings.ToLower(k)] = strings.Join(v, ", ")
					}
					send(rmtFrame{"t": "hres", "id": id, "status": res.StatusCode, "headers": h})
					buf := make([]byte, 32<<10)
					for {
						n, err := res.Body.Read(buf)
						if n > 0 {
							send(rmtFrame{"t": "hchunk", "id": id, "b": append([]byte(nil), buf[:n]...)})
						}
						if err == io.EOF {
							send(rmtFrame{"t": "hend", "id": id})
							return
						}
						if err != nil {
							send(rmtFrame{"t": "herr", "id": id, "message": err.Error()})
							return
						}
					}
				}()
			case "hcancel":
				mu.Lock()
				if c := stops[id]; c != nil {
					c()
				}
				mu.Unlock()
			case "wopen":
				path := rmtStr(f["path"])
				go func() {
					up, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(upstream, "http")+path, nil)
					if err != nil {
						send(rmtFrame{"t": "werr", "id": id, "message": err.Error()})
						return
					}
					up.SetReadLimit(64 << 20)
					mu.Lock()
					socks[id] = up
					mu.Unlock()
					send(rmtFrame{"t": "wopened", "id": id})
					for {
						typ, data, err := up.Read(ctx)
						if err != nil {
							code := int(websocket.CloseStatus(err))
							if code < 0 {
								code = 1006
							}
							send(rmtFrame{"t": "wclose", "id": id, "code": code})
							return
						}
						if typ == websocket.MessageText {
							send(rmtFrame{"t": "wmsg", "id": id, "s": string(data)})
						} else {
							send(rmtFrame{"t": "wmsg", "id": id, "b": data})
						}
					}
				}()
			case "wmsg":
				mu.Lock()
				up := socks[id]
				mu.Unlock()
				if up == nil {
					continue
				}
				if s, ok := f["s"].(string); ok {
					_ = up.Write(ctx, websocket.MessageText, []byte(s))
				} else if b, ok := f["b"].([]byte); ok {
					_ = up.Write(ctx, websocket.MessageBinary, b)
				}
			case "wclose":
				mu.Lock()
				up := socks[id]
				delete(socks, id)
				mu.Unlock()
				if up != nil {
					up.Close(websocket.StatusNormalClosure, "")
				}
			}
		}
	}))
	return srv.URL, func() {
		leave()
		srv.Close()
	}
}
