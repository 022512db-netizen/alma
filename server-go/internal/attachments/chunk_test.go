package attachments

import (
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
)

func TestG161ChunkedUpload(t *testing.T) {
	s := &Service{DataDir: t.TempDir()}
	reg := router.New("")
	s.Register(reg)
	do := func(target, ct, body string, hdr ...string) (int, string, error) {
		t.Helper()
		req := httptest.NewRequest("POST", target, strings.NewReader(body))
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Add(hdr[i], hdr[i+1])
		}
		rt := reg.Lookup(req)
		if rt == nil {
			t.Fatal("no route", target)
		}
		rec := httptest.NewRecorder()
		err := rt.Handler(rec, req, []byte(body), false)
		return rec.Code, strings.TrimSpace(rec.Body.String()), err
	}
	bin := "application/octet-stream"
	chunk := func(id, off, body string) (int, string) {
		t.Helper()
		code, b, err := do("/api/attachments/chunk", bin, body, "X-Alma-Upload", id, "X-Alma-Offset", off)
		if err != nil {
			t.Fatal(err)
		}
		return code, b
	}
	id := "upload_0001"
	if code, b := chunk(id, "0", "hello "); code != 200 || b != `{"size":6}` {
		t.Fatal(code, b)
	}
	// A retried chunk (the answer got lost) is told where the upload is.
	if code, b := chunk(id, "0x2", "llo "); code != 409 || b != `{"error":"Upload is at 6, not 2","size":6}` {
		t.Fatal(code, b)
	}
	if code, b := chunk(id, " 6 ", "world"); code != 200 || b != `{"size":11}` {
		t.Fatal(code, b)
	}
	for _, c := range [][3]string{
		{"short", "0", `{"error":"Bad upload id"}`},
		{"../../../etc", "0", `{"error":"Bad upload id"}`},
		{id, "-1", `{"error":"Bad offset"}`},
		{id, "1.5", `{"error":"Bad offset"}`},
		{id, "1e400", `{"error":"Bad offset"}`},
		{id, "abc", `{"error":"Bad offset"}`},
	} {
		if code, b := chunk(c[0], c[1], "x"); code != 400 || b != c[2] {
			t.Fatal(c, code, b)
		}
	}
	// No offset header is NaN; no bytes is its own 400.
	if code, b, _ := do("/api/attachments/chunk", bin, "x", "X-Alma-Upload", id); code != 400 || b != `{"error":"Bad offset"}` {
		t.Fatal(code, b)
	}
	if code, b, _ := do("/api/attachments/chunk", bin, "", "X-Alma-Upload", id, "X-Alma-Offset", "11"); code != 400 || b != `{"error":"No file bytes in request body"}` {
		t.Fatal(code, b)
	}

	finish := func(body string) (int, string) {
		t.Helper()
		code, b, err := do("/api/attachments/chunk/finish", "application/json", body)
		if err != nil {
			t.Fatal(err)
		}
		return code, b
	}
	if code, b := finish(`{"upload":"` + id + `"}`); code != 400 || b != `{"error":"upload and size are required"}` {
		t.Fatal(code, b)
	}
	if code, b := finish(`{"upload":"` + id + `","size":12}`); code != 409 || b != `{"error":"Upload has 11 of 12 bytes","size":11}` {
		t.Fatal(code, b)
	}
	code, b := finish(`{"upload":"` + id + `","size":11,"filename":"My%20Deck.PPTX"}`)
	// sha256("hello world")[:16]
	want := filepath.Join(s.DataDir, "gallery_cache", "attachment-b94d27b9934d3e08.pptx")
	if code != 200 || !strings.Contains(b, `"filename":"attachment-b94d27b9934d3e08.pptx","size":11`) {
		t.Fatal(code, b)
	}
	if got, _ := os.ReadFile(want); string(got) != "hello world" {
		t.Fatal(string(got))
	}
	if _, err := os.Stat(filepath.Join(s.DataDir, "gallery_cache", ".uploads", id+".part")); !os.IsNotExist(err) {
		t.Fatal("part kept", err)
	}
	// The same bytes again land on the same file.
	if code, b := chunk("upload_0002", "0", "hello world"); code != 200 {
		t.Fatal(code, b)
	}
	if code, b := finish(`{"upload":"upload_0002","size":11,"filename":"x.pptx"}`); code != 200 || !strings.Contains(b, `attachment-b94d27b9934d3e08.pptx`) {
		t.Fatal(code, b)
	}
	// Offset 0 starts an upload over.
	chunk("upload_0003", "0", "abc")
	if code, b := chunk("upload_0003", "0", "z"); code != 200 || b != `{"size":1}` {
		t.Fatal(code, b)
	}

	// Node's: a repeated header, a JSON chunk, bad JSON at finish, no data dir.
	for _, c := range []struct {
		target, ct, body string
		hdr              []string
	}{
		{"/api/attachments/chunk", bin, "x", []string{"X-Alma-Upload", id, "X-Alma-Upload", id, "X-Alma-Offset", "0"}},
		{"/api/attachments/chunk", bin, "x", []string{"X-Alma-Upload", id, "X-Alma-Offset", "0", "Content-Encoding", "gzip"}},
		{"/api/attachments/chunk/finish", "application/json", "{bad", nil},
	} {
		if _, _, err := do(c.target, c.ct, c.body, c.hdr...); !errors.Is(err, httpx.ErrDefer) {
			t.Fatal(c.target, err)
		}
	}
	empty := &Service{}
	r2 := router.New("")
	empty.Register(r2)
	req := httptest.NewRequest("POST", "/api/attachments/chunk", strings.NewReader("x"))
	if err := r2.Lookup(req).Handler(httptest.NewRecorder(), req, []byte("x"), false); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
}

func TestG161JSSafeInt(t *testing.T) {
	for _, c := range []struct {
		in   string
		want int64
		ok   bool
	}{
		{"0", 0, true}, {"", 0, true}, {"  ", 0, true}, {" 12\t", 12, true}, {"0x10", 16, true},
		{"0b11", 3, true}, {"0o7", 7, true}, {"1e3", 1000, true}, {"+5", 5, true}, {"10.0", 10, true},
		{"1.5", 0, false}, {"Infinity", 0, false}, {"NaN", 0, false}, {"1_000", 0, false},
		{"0x", 0, false}, {"9007199254740992", 0, false}, {"abc", 0, false},
	} {
		got, ok := jsSafeInt(c.in, true)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("%q: %d %v", c.in, got, ok)
		}
	}
	if _, ok := jsSafeInt("", false); ok {
		t.Error("missing header passed")
	}
}
