//go:build contract

package contract

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// A chat turn on an image-output model (handleImageGenerationRequest): the
// volcengine, openrouter and gpt-image branches against a local stub image
// provider (never a real image API). Go sends these calls and writes the
// gallery_cache file (internal/threadshttp/imagegen.go); the golden is
// recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtImageGenGolden sh scripts/contract.sh node
//	CT_RUN=TestCtImageGenGolden sh scripts/contract.sh go
//	ALMA_NODE_IMAGE_GEN=1 CT_RUN=TestCtImageGenGolden sh scripts/contract.sh go
//
// Normalised: the provider ids, the thread's message ids, the generated
// filename's Date.now(), the prompt's sent-at stamp, the server port in gallery_cache URLs, and the
// multipart boundary's random digits (its shape is checked).

// a 1x1 PNG
const ctPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="

type ctImageStub struct {
	srv  *httptest.Server
	mu   sync.Mutex
	reqs map[string][]string // tag -> request summaries
	uas  []string
}

var ctImageTag = regexp.MustCompile(`ct-img\[[a-z0-9 -]+\]`)
var undiciBoundary = regexp.MustCompile(`^multipart/form-data; boundary=----formdata-undici-0\d{11}$`)

func newCtImageStub(t *testing.T) *ctImageStub {
	s := &ctImageStub{reqs: map[string][]string{}}
	pngBytes, _ := base64.StdEncoding.DecodeString(ctPNG)
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/files/") {
			// downloads: /files/<status>/<content-type, with _ for />
			parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/files/"), "/", 2)
			if len(parts) == 2 && parts[1] != "none" {
				w.Header().Set("Content-Type", strings.ReplaceAll(parts[1], "_", "/"))
			} else {
				w.Header()["Content-Type"] = nil
			}
			code := 200
			fmt.Sscan(parts[0], &code)
			w.WriteHeader(code)
			w.Write(pngBytes)
			return
		}
		body, _ := io.ReadAll(r.Body)
		ct := r.Header.Get("Content-Type")
		var sum []string
		sum = append(sum, r.Method+" "+r.URL.Path)
		var hs []string
		for k, vs := range r.Header {
			lk := strings.ToLower(k)
			if lk == "authorization" || strings.HasPrefix(lk, "x-ct") || (lk == "content-type" && !strings.HasPrefix(ct, "multipart/")) {
				hs = append(hs, lk+"="+strings.Join(vs, " | "))
			}
		}
		sort.Strings(hs)
		sum = append(sum, "  headers "+strings.Join(hs, " "))
		var prompt string
		if strings.HasPrefix(ct, "multipart/") {
			sum = append(sum, fmt.Sprintf("  multipart undici boundary=%v", undiciBoundary.MatchString(ct)))
			_, params, _ := mime.ParseMediaType(ct)
			mr := multipart.NewReader(bytes.NewReader(body), params["boundary"])
			for {
				p, err := mr.NextPart()
				if err != nil {
					break
				}
				b, _ := io.ReadAll(p)
				if p.FileName() != "" {
					h := sha256.Sum256(b)
					sum = append(sum, fmt.Sprintf("  part %s file=%q type=%q %d bytes %s", p.FormName(), p.FileName(), p.Header.Get("Content-Type"), len(b), hex.EncodeToString(h[:4])))
				} else {
					sum = append(sum, fmt.Sprintf("  part %s = %q", p.FormName(), string(b)))
					if p.FormName() == "prompt" {
						prompt = string(b)
					}
				}
			}
			sum = append(sum, fmt.Sprintf("  multipart length %d", len(body)))
		} else {
			sum = append(sum, "  body "+string(body))
			var m map[string]any
			json.Unmarshal(body, &m)
			prompt, _ = m["prompt"].(string)
		}
		tag := ctImageTag.FindString(prompt)
		s.mu.Lock()
		s.reqs[tag] = append(s.reqs[tag], sum...)
		s.uas = append(s.uas, r.Header.Get("User-Agent"))
		s.mu.Unlock()
		dl := "http://" + r.Host + "/files/"
		reply := func(code int, ctype, text string) {
			if ctype != "" {
				w.Header().Set("Content-Type", ctype)
			}
			w.WriteHeader(code)
			io.WriteString(w, text)
		}
		switch {
		case strings.Contains(tag, "b64"):
			reply(200, "application/json", `{"data":[{"b64_json":"`+ctPNG+`"}]}`)
		case strings.Contains(tag, "jpeg media"):
			reply(200, "application/json", `{"data":[{"b64_json":"`+ctPNG+`","media_type":"image/jpeg"}]}`)
		case strings.Contains(tag, "url webp"):
			reply(200, "application/json", `{"data":[{"url":"`+dl+`200/image_webp"}]}`)
		case strings.Contains(tag, "url text"):
			reply(200, "application/json", `{"data":[{"url":"`+dl+`200/text_plain"}]}`)
		case strings.Contains(tag, "url nocontenttype"):
			reply(200, "application/json", `{"data":[{"url":"`+dl+`200/none"}]}`)
		case strings.Contains(tag, "url 404"):
			reply(200, "application/json", `{"data":[{"url":"`+dl+`404/image_png"}]}`)
		case strings.Contains(tag, "bad json"):
			reply(200, "application/json", `{"data":[{"b64_json": nope}]}`)
		case strings.Contains(tag, "bom json"):
			reply(200, "application/json", "\xEF\xBB\xBF"+`{"data":[{"b64_json":"`+ctPNG+`"}]}`)
		case strings.Contains(tag, "number json"):
			reply(200, "application/json", `{"data":[{"b64_json":12345678}]}`)
		case strings.Contains(tag, "empty list"):
			reply(200, "application/json", `{"data":[]}`)
		case strings.Contains(tag, "empty item"):
			reply(200, "application/json", `{"data":[{}]}`)
		case strings.Contains(tag, "null body"):
			reply(200, "application/json", `null`)
		case strings.Contains(tag, "status 500"):
			reply(500, "text/plain", "\xEF\xBB\xBFboom \xff\xfe 中")
		case strings.Contains(tag, "status 429"):
			reply(429, "application/json", `{"error":{"message":"slow down"}}`)
		default:
			reply(400, "text/plain", "unknown tag "+tag)
		}
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func TestCtImageGenGolden(t *testing.T) {
	// route: WS /ws/threads
	// route: POST /api/providers
	// route: PUT /api/providers/:id/models
	// route: DELETE /api/providers/:id
	// route: PUT /api/settings
	// route: USE /api/gallery/cache
	c := newClient(t)
	stub := newCtImageStub(t)
	ctPatchSettings(t, c, map[string]any{"imageGen": map[string]any{"aspectRatio": "16:9"}})

	provider := func(typ, model string, extra map[string]any) string {
		id := uniq("ct-img-" + typ)
		body := map[string]any{"id": id, "name": "CT img " + typ, "type": typ, "apiKey": "ct-key", "baseURL": stub.srv.URL + "/v1/",
			"enabled": true, "models": []string{model}}
		for k, v := range extra {
			body[k] = v
		}
		c.post("/api/providers", body).Want(201)
		t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })
		entry := map[string]any{"id": model, "capabilityOverrides": map[string]any{"imageOutput": true}}
		c.put("/api/providers/"+esc(id)+"/models", map[string]any{"models": []string{model}, "availableModels": []any{entry}}).Want(200)
		return id + ":" + model
	}
	openai := provider("openai", "gpt-image-1", nil)
	volc := provider("volcengine", "ct-seedream", nil)
	orouter := provider("openrouter", "ct/flux", map[string]any{"customHeaders": `{"X-Ct-One":"1","Authorization":"Bearer ct-override"}`})

	ref := map[string]any{"type": "file", "mediaType": "image/png", "url": "data:image/png;base64," + ctPNG, "filename": "ref.png"}
	refJPEG := map[string]any{"type": "file", "mediaType": "image/jpeg", "url": "data:image/jpeg;base64," + ctPNG + "?!"}
	legs := []struct {
		label, model string
		refs         []any
	}{
		{"openai b64", openai, nil},
		{"openai bom json", openai, nil},
		{"openai url webp", openai, nil},
		{"openai url text", openai, nil},
		{"openai url nocontenttype", openai, nil},
		{"openai url 404", openai, nil},
		{"openai bad json", openai, nil},
		{"openai number json", openai, nil},
		{"openai empty list", openai, nil},
		{"openai empty item", openai, nil},
		{"openai null body", openai, nil},
		{"openai status 500", openai, nil},
		{"openai status 429", openai, nil},
		{"openai edit b64", openai, []any{ref}},
		{"openai edits two b64", openai, []any{ref, refJPEG}},
		{"volc b64", volc, nil},
		{"volc edit url webp", volc, []any{ref}},
		{"volc two b64", volc, []any{ref, refJPEG}},
		{"volc empty item", volc, nil},
		{"volc status 500", volc, nil},
		{"router b64", orouter, nil},
		{"router jpeg media", orouter, []any{ref}},
		{"router empty item", orouter, nil},
		{"router status 429", orouter, nil},
	}
	port := regexp.MustCompile(`http://localhost:\d+/`)
	sentAt := regexp.MustCompile(`\[Message sent-at: [^\]]*\]`)
	genName := regexp.MustCompile(`^generated-\d+\.`)
	var lines []string
	for _, leg := range legs {
		tag := "ct-img[" + leg.label + "]"
		tid := str(ctThread(t, c, map[string]any{"model": leg.model})["id"])
		ws := wsDial(t, "/ws/threads")
		mark := ws.mark()
		parts := append([]any{map[string]any{"type": "text", "text": "draw " + tag}}, leg.refs...)
		ws.send(map[string]any{"type": "generate_response", "data": map[string]any{
			"threadId": tid, "model": leg.model, "enabledMCPServerIds": []string{},
			"userMessage": map[string]any{"role": "user", "parts": parts},
		}})
		ws.waitFor(mark, 60*time.Second, tag+" assistant row", func(m map[string]any) bool {
			return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "message", "role") == "assistant"
		})
		ws.waitFor(mark, 20*time.Second, tag+" thread_generating false", func(m map[string]any) bool {
			return threadEvent("thread_generating", tid)(m) && dig(m, "data", "isGenerating") == false
		})
		lines = append(lines, "== "+leg.label)
		var types []string
		for _, m := range ws.since(mark) {
			if dig(m, "data", "id") != tid && dig(m, "data", "threadId") != tid {
				continue
			}
			typ := str(m["type"])
			switch typ {
			case "memory_retrieval_progress":
				continue // memory retrieval's own progress; not image generation
			case "image_generating":
				typ += " model=" + strings.SplitN(str(dig(m, "data", "model")), ":", 2)[0]
			case "generation_error":
				typ += " " + string(mustJSON(dig(m, "data", "error")))
			case "thread_generating":
				typ += fmt.Sprint(" ", dig(m, "data", "isGenerating"))
			case "message_added":
				typ += " " + str(dig(m, "data", "message", "role"))
			}
			types = append(types, typ)
		}
		lines = append(lines, "events "+strings.Join(types, ", "))
		stub.mu.Lock()
		for _, l := range stub.reqs[tag] {
			lines = append(lines, sentAt.ReplaceAllString(l, "[Message sent-at: <T>]"))
		}
		stub.mu.Unlock()
		ids, rows := tfRows(t, c, tid)
		last := rows[ids[len(ids)-1]]
		for _, p := range dig(last, "message", "parts").([]any) {
			pm := p.(map[string]any)
			switch pm["type"] {
			case "text":
				lines = append(lines, "text "+string(mustJSON(pm["text"])))
			case "file":
				u := str(pm["url"])
				if len(u) > 120 {
					u = u[:120] + fmt.Sprintf("...(%d)", len(u))
				}
				lines = append(lines, fmt.Sprintf("file %s mediaType=%s url=%s", genName.ReplaceAllString(str(pm["filename"]), "generated-<T>."),
					str(pm["mediaType"]), port.ReplaceAllString(u, "http://localhost:<PORT>/")))
				if i := strings.Index(u, "/api/gallery/cache/"); i >= 0 {
					r := c.get(u[i:])
					h := sha256.Sum256(r.Body)
					lines = append(lines, fmt.Sprintf("  cache file %d %d bytes %s", r.Status, len(r.Body), hex.EncodeToString(h[:4])))
				}
			default:
				lines = append(lines, "part "+str(pm["type"]))
			}
		}
	}
	stub.mu.Lock()
	t.Logf("provider user agents: %q", stub.uas)
	stub.mu.Unlock()
	goldenCompare(t, "image-gen.golden.txt", lines)
}
