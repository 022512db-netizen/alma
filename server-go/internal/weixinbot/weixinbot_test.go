package weixinbot

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ilink is a fake iLink Bot API + CDN: getupdates hands out the queued
// answers in turn (then waits), every other request is recorded.
type ilink struct {
	t       *testing.T
	srv     *httptest.Server
	mu      sync.Mutex
	updates []string
	reqs    []string // "<path> <body>"
	uploads [][]byte
	headers []http.Header
	sendErr string // a sendmessage answer
	stale   string // a context token sendmessage refuses as expired
	cdnCode []int  // CDN upload status codes in turn (200 after)
}

func newIlink(t *testing.T) *ilink {
	f := &ilink{t: t}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *ilink) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	switch r.URL.Path {
	case "/ilink/bot/getupdates":
		if len(f.updates) == 0 {
			f.mu.Unlock()
			select {
			case <-r.Context().Done():
			case <-time.After(3 * time.Second):
			}
			_, _ = io.WriteString(w, `{"ret":0,"msgs":[]}`)
			return
		}
		u := f.updates[0]
		f.updates = f.updates[1:]
		f.reqs = append(f.reqs, r.URL.Path+" "+string(body))
		f.mu.Unlock()
		_, _ = io.WriteString(w, u)
		return
	case "/cdn/upload":
		f.uploads = append(f.uploads, body)
		code := 200
		if len(f.cdnCode) > 0 {
			code = f.cdnCode[0]
			f.cdnCode = f.cdnCode[1:]
		}
		f.reqs = append(f.reqs, r.URL.Path+" "+r.Header.Get("Content-Type"))
		f.mu.Unlock()
		if code == 200 {
			w.Header().Set("x-encrypted-param", "DLPARAM")
		}
		w.WriteHeader(code)
		return
	case "/cdn/media.bin":
		f.mu.Unlock()
		key, _ := hex.DecodeString("00112233445566778899aabbccddeeff")
		_, _ = w.Write(encryptAesEcb([]byte("PNGDATA"), key))
		return
	}
	f.reqs = append(f.reqs, r.URL.Path+" "+string(body))
	f.headers = append(f.headers, r.Header.Clone())
	sendErr := f.sendErr
	if f.stale != "" && strings.Contains(string(body), `"context_token":"`+f.stale+`"`) {
		sendErr = `{"ret":-2,"errmsg":"prepare failed"}`
	}
	f.mu.Unlock()
	switch r.URL.Path {
	case "/ilink/bot/getconfig":
		_, _ = io.WriteString(w, `{"ret":0,"typing_ticket":"TT"}`)
	case "/ilink/bot/getuploadurl":
		_, _ = io.WriteString(w, `{"ret":0,"upload_full_url":" `+f.srv.URL+`/cdn/upload "}`)
	case "/ilink/bot/sendmessage":
		if sendErr != "" {
			_, _ = io.WriteString(w, sendErr)
			return
		}
		_, _ = io.WriteString(w, `{"ret":0,"msg":{"svrid":12345678901234567890}}`)
	default:
		_, _ = io.WriteString(w, `{"ret":0}`)
	}
}

func (f *ilink) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.reqs...)
}

var (
	uuidRe = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}`)
	hex32R = regexp.MustCompile(`"[0-9a-f]{32}"`)
)

func mask(s string) string {
	s = uuidRe.ReplaceAllString(s, "<uuid>")
	return hex32R.ReplaceAllString(s, `"<hex>"`)
}

func newBot(t *testing.T, f *ilink, h Handler) (*Bot, string) {
	dir := t.TempDir()
	creds := `{"bot_token":"TOK","base_url":"` + f.srv.URL + `","bot_id":"b","user_id":"u"}`
	if err := os.WriteFile(filepath.Join(dir, "credentials.json"), []byte(creds), 0o600); err != nil {
		t.Fatal(err)
	}
	b := New(Config{StateDir: dir, OnMessage: h, Logf: func(string, ...any) {}, LogDir: t.TempDir(),
		Debounce: 50 * time.Millisecond, MediaWait: 300 * time.Millisecond, TypingEvery: time.Hour})
	t.Cleanup(b.Stop)
	return b, dir
}

func TestSendTextExactBytes(t *testing.T) {
	f := newIlink(t)
	b, _ := newBot(t, f, nil)
	if err := b.SendText(context.Background(), "wxid_a", "## Hi\n**bold** `x` [l](http://u)"); err != nil {
		t.Fatal(err)
	}
	got := mask(strings.Join(f.requests(), "\n"))
	want := `/ilink/bot/sendmessage {"msg":{"to_user_id":"wxid_a","from_user_id":"","client_id":"<uuid>","message_type":2,"message_state":2,"context_token":"","item_list":[{"type":1,"text_item":{"text":"Hi\nbold x l (http://u)"}}]},"base_info":{"channel_version":"0.1.0"}}`
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	h := f.headers[0]
	if h.Get("Authorization") != "Bearer TOK" || h.Get("AuthorizationType") != "ilink_bot_token" || h.Get("Content-Type") != "application/json" {
		t.Fatalf("headers %v", h)
	}
	uin, _ := base64.StdEncoding.DecodeString(h.Get("X-WECHAT-UIN"))
	if !regexp.MustCompile(`^\d+$`).Match(uin) {
		t.Fatalf("uin %q", uin)
	}
	// The sent text is remembered under the exact (string) server id.
	if got := b.recent.lookup([]string{"12345678901234567890"}); got != "Hi\nbold x l (http://u)" {
		t.Fatalf("recent %q", got)
	}
}

func TestSendErrorAndNoLogin(t *testing.T) {
	f := newIlink(t)
	f.sendErr = `{"ret":-2,"errcode":0,"errmsg":"bad"}`
	b, _ := newBot(t, f, nil)
	if err := b.SendText(context.Background(), "u", "x"); err == nil || err.Error() != "sendmessage failed: ret=-2 errcode=0 bad — "+expiredHint {
		t.Fatalf("err %v", err)
	}
	b.Forget()
	if err := b.SendText(context.Background(), "u", "x"); err != nil || len(f.requests()) != 1 {
		t.Fatalf("a send without a login: %v %v", err, f.requests())
	}
}

func TestSendMediaExactBytes(t *testing.T) {
	f := newIlink(t)
	f.cdnCode = []int{500}
	b, _ := newBot(t, f, nil)
	p := filepath.Join(t.TempDir(), "doc.pdf")
	_ = os.WriteFile(p, []byte("0123456789abcdef"), 0o644)
	if err := b.SendMedia(context.Background(), "u", p, "**cap**"); err != nil {
		t.Fatal(err)
	}
	got := mask(strings.Join(f.requests(), "\n"))
	want := strings.Join([]string{
		`/ilink/bot/getuploadurl {"filekey":"<hex>","media_type":3,"to_user_id":"u","rawsize":16,"rawfilemd5":"<hex>","filesize":32,"no_need_thumb":true,"aeskey":"<hex>","base_info":{"channel_version":"0.1.0"}}`,
		`/cdn/upload application/octet-stream`,
		`/cdn/upload application/octet-stream`,
		`/ilink/bot/sendmessage {"msg":{"to_user_id":"u","from_user_id":"","client_id":"<uuid>","message_type":2,"message_state":2,"context_token":"","item_list":[{"type":1,"text_item":{"text":"cap"}}]},"base_info":{"channel_version":"0.1.0"}}`,
		`/ilink/bot/sendmessage {"msg":{"to_user_id":"u","from_user_id":"","client_id":"<uuid>","message_type":2,"message_state":2,"context_token":"","item_list":[{"type":4,"file_item":{"media":{"encrypt_query_param":"DLPARAM","aes_key":"<b64>","encrypt_type":1},"file_name":"doc.pdf","len":"16"}}]},"base_info":{"channel_version":"0.1.0"}}`,
	}, "\n")
	got = regexp.MustCompile(`"aes_key":"[^"]+"`).ReplaceAllString(got, `"aes_key":"<b64>"`)
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	// The upload decrypts with the key getuploadurl announced, and aes_key
	// is base64 of that key's hex string.
	reqs := f.requests()
	up, _ := jsonx.Parse([]byte(strings.TrimPrefix(reqs[0], "/ilink/bot/getuploadurl ")))
	keyHex := jsonx.ToString(up.(*jsonx.Object).Val("aeskey"))
	key, _ := hex.DecodeString(keyHex)
	plain, err := decryptAesEcb(f.uploads[1], key)
	if err != nil || string(plain) != "0123456789abcdef" {
		t.Fatalf("upload %q %v", plain, err)
	}
	if !strings.Contains(reqs[4], `"aes_key":"`+base64.StdEncoding.EncodeToString([]byte(keyHex))+`"`) {
		t.Fatalf("aes_key: %s", reqs[4])
	}
	// A missing file is Node's readFile error.
	err = b.SendMedia(context.Background(), "u", "/nonexistent/x.png", nil)
	if err == nil || err.Error() != "ENOENT: no such file or directory, open '/nonexistent/x.png'" {
		t.Fatalf("missing: %v", err)
	}
	f.cdnCode = []int{413}
	if err := b.SendMedia(context.Background(), "u", p, nil); err == nil || !strings.HasPrefix(err.Error(), "CDN upload client error 413: ") {
		t.Fatalf("4xx: %v", err)
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPollMergeAndReply(t *testing.T) {
	f := newIlink(t)
	f.updates = []string{
		`{"ret":0,"get_updates_buf":"C1","msgs":[` +
			`{"message_type":1,"message_id":11,"from_user_id":"wx_u","context_token":"CT1","item_list":[{"type":1,"text_item":{"text":"first"},"msg_id":98765432109876543210}]},` +
			`{"message_type":1,"message_id":11,"from_user_id":"wx_u","context_token":"CT1","item_list":[{"type":1,"text_item":{"text":"dup"}}]},` +
			`{"message_type":2,"message_id":12,"from_user_id":"wx_u","item_list":[{"type":1,"text_item":{"text":"bot echo"}}]},` +
			`{"message_type":1,"message_id":13,"from_user_id":"wx_u","context_token":"CT2","item_list":[{"type":1,"text_item":{"text":"second"},"ref_msg":{"msg_id":98765432109876543210}}]}]}`,
	}
	type call struct {
		user, text, tok string
	}
	got := make(chan call, 4)
	b, dir := newBot(t, f, func(user, text, tok string, media []Media) (Reply, error) {
		got <- call{user, text, tok}
		return Reply{Text: "reply **x**"}, nil
	})
	b.Start()
	var c call
	select {
	case c = <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("no message")
	}
	want := call{"wx_u", "first[引用: first]\nsecond", "CT2"}
	if c != want {
		t.Fatalf("got %+v want %+v", c, want)
	}
	waitFor(t, "the reply", func() bool {
		for _, r := range f.requests() {
			if strings.Contains(r, `"text":"reply x"`) {
				return true
			}
		}
		return false
	})
	b.Stop()
	if d, _ := os.ReadFile(filepath.Join(dir, "cursor.json")); string(d) != `{"cursor":"C1"}` {
		t.Fatalf("cursor %s", d)
	}
	if d, _ := os.ReadFile(filepath.Join(dir, "context-tokens.json")); string(d) != `{"wx_u":"CT2"}` {
		t.Fatalf("context tokens %s", d)
	}
	if st, _ := os.Stat(filepath.Join(dir, "context-tokens.json")); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
	d, _ := os.ReadFile(filepath.Join(dir, "recent-texts.json"))
	if !strings.Contains(string(d), `["98765432109876543210","first"]`) || !strings.Contains(string(d), `"reply x"]`) {
		t.Fatalf("recent texts %s", d)
	}
	reqs := f.requests()
	if !strings.HasPrefix(reqs[0], `/ilink/bot/getupdates {"get_updates_buf":"","base_info":{"channel_version":"0.1.0"}}`) {
		t.Fatalf("getupdates %s", reqs[0])
	}
	joined := strings.Join(reqs, "\n")
	for _, w := range []string{
		`/ilink/bot/getconfig {"ilink_user_id":"wx_u","context_token":"CT2","base_info":{"channel_version":"0.1.0"}}`,
		`/ilink/bot/sendtyping {"ilink_user_id":"wx_u","typing_ticket":"TT","status":1,"base_info":{"channel_version":"0.1.0"}}`,
		`"context_token":"CT2","item_list":[{"type":1,"text_item":{"text":"reply x"}}]`,
	} {
		if !strings.Contains(joined, w) {
			t.Fatalf("missing %s in\n%s", w, joined)
		}
	}
	// A restarted bot reads the cursor and the tokens back.
	b2 := New(Config{StateDir: dir, Logf: func(string, ...any) {}, LogDir: t.TempDir()})
	if b2.contextToken("wx_u") != "CT2" || b2.loadCursor() != "C1" || b2.recent.lookup([]string{"98765432109876543210"}) != "first" {
		t.Fatal("state not read back")
	}
}

func TestMediaDownloadAndHandlerError(t *testing.T) {
	f := newIlink(t)
	f.updates = []string{
		`{"ret":0,"msgs":[{"message_type":1,"message_id":1,"from_user_id":"u","context_token":"C","item_list":[{"type":2,"image_item":{"aeskey":"00112233445566778899aabbccddeeff","media":{"full_url":"` + f.srv.URL + `/cdn/media.bin"}}}]}]}`,
	}
	got := make(chan []Media, 1)
	b, _ := newBot(t, f, func(user, text, tok string, media []Media) (Reply, error) {
		got <- media
		return Reply{}, io.ErrUnexpectedEOF
	})
	b.Start()
	select {
	case m := <-got:
		if len(m) != 1 || m[0].Type != "image" || string(m[0].Data) != "PNGDATA" || m[0].MimeType != "image/jpeg" {
			t.Fatalf("media %+v", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no message")
	}
	waitFor(t, "the error reply", func() bool {
		return strings.Contains(strings.Join(f.requests(), "\n"), `"text":"⚠️ Error:\nunexpected EOF"`)
	})
}

func TestStaleTokenStatus(t *testing.T) {
	f := newIlink(t)
	f.updates = []string{`{"errcode":-14,"errmsg":"session timeout"}`}
	b, _ := newBot(t, f, nil)
	b.Start()
	waitFor(t, "stale", b.TokenStale)
	st := b.Status()
	if st.Val("running") != true || st.Val("loggedIn") != false {
		t.Fatalf("status %s", jsonx.MarshalString(st))
	}
	b.Stop()
	if b.Status().Val("startedAt") != nil || b.Running() {
		t.Fatal("still running")
	}
}

func TestHelpers(t *testing.T) {
	v, err := parseWeixinJSON(`{"msg_id":18446744073709551615,"client_id":5,"x":[{"svrid":1}]}`)
	if err != nil || jsonx.MarshalString(v) != `{"msg_id":"18446744073709551615","client_id":5,"x":[{"svrid":"1"}]}` {
		t.Fatalf("%s %v", jsonx.MarshalString(v), err)
	}
	if m := markdownToPlainText("```go\ncode\n```\n\n\n\n# T\n![alt](x.png) __u__"); m != "code\n\nT\n!alt (x.png) u" {
		t.Fatalf("md %q", m)
	}
	for in, want := range map[string]string{"a/b.PNG": "image/png", "x": "application/octet-stream", "a.b/c": "application/octet-stream", "f.docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document"} {
		if got := mimeFromFilename(in); got != want {
			t.Fatalf("%s: %s", in, got)
		}
	}
	k := []byte("0123456789abcdef")
	for _, raw := range []string{hex.EncodeToString(k), base64.StdEncoding.EncodeToString(k), base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(k)))} {
		got, err := parseAesKey(raw)
		if err != nil || string(got) != string(k) {
			t.Fatalf("%s: %q %v", raw, got, err)
		}
	}
	if d, err := decryptAesEcb(encryptAesEcb([]byte("hello"), k), k); err != nil || string(d) != "hello" {
		t.Fatalf("aes %q %v", d, err)
	}
	store := newRecentTexts(3, "")
	store.remember([]string{"1"}, " one ")
	if q := quoteContext(map[string]any{}, store); q != "" {
		t.Fatalf("non-object ref %q", q)
	}
	ref, _ := jsonx.Parse([]byte(`{"svrid":"1"}`))
	if q := quoteContext(ref, store); q != "[引用: one]" {
		t.Fatalf("%q", q)
	}
	ref, _ = jsonx.Parse([]byte(`{"svrid":"9"}`))
	if q := quoteContext(ref, store); q != "[引用了一条消息（编号 9），但无法还原其内容 / quoted a message whose content could not be restored]" {
		t.Fatalf("%q", q)
	}
	s := newSeenSet(4)
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		s.checkAndMark(id)
	}
	if s.checkAndMark("a") || !s.checkAndMark("e") {
		t.Fatal("seen set trim")
	}
	if encodeURIComponent("a b/c~") != "a%20b%2Fc~" {
		t.Fatal("encodeURIComponent")
	}
}

// TestExpiredContextTokenSendsWithout: a routine's push long after the
// user's last message gets ret -2 "prepare failed" for the expired token;
// the send goes again without it, and the token is dropped so the next
// send doesn't trip on it (Discord: 南京最清纯).
func TestExpiredContextTokenSendsWithout(t *testing.T) {
	f := newIlink(t)
	f.stale = "OLD"
	b, dir := newBot(t, f, nil)
	b.mu.Lock()
	b.setContextToken("wx_u", "OLD")
	b.saveContextTokens()
	b.mu.Unlock()
	if err := b.SendText(context.Background(), "wx_u", "daily report"); err != nil {
		t.Fatal(err)
	}
	reqs := f.requests()
	if len(reqs) != 2 || !strings.Contains(reqs[0], `"context_token":"OLD"`) || !strings.Contains(reqs[1], `"context_token":""`) {
		t.Fatalf("one send with the token, one without: %v", reqs)
	}
	if b.contextToken("wx_u") != "" {
		t.Fatal("the expired token was kept")
	}
	if data, _ := os.ReadFile(filepath.Join(dir, contextTokensFile)); strings.Contains(string(data), "OLD") {
		t.Fatalf("the expired token stays on disk: %s", data)
	}
	if err := b.SendText(context.Background(), "wx_u", "next"); err != nil || len(f.requests()) != 3 {
		t.Fatalf("the next send goes straight without a token: %v %v", err, f.requests())
	}
}
