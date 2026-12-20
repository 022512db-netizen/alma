package herdr

// GET /api/herdr/sent?pane=&path= — a file an agent in a herdr pane sent
// the user with `alma send file|photo|widget …` (electron/herdr/send-skill.ts),
// for the phone to open from its card or draw as a widget. Only a path that a finished,
// successful `alma send` in the pane's own transcript names is served, so
// the route hands out nothing an agent did not send. The desktop reads
// the same calls in desktop-native/internal/app/hdc_filecards.go.

import (
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/yetone/alma/server-go/internal/herdrtranscript"
	"github.com/yetone/alma/server-go/internal/httpx"
)

// sentState keeps, per session file, how far it was read and the files
// its calls sent, so a card's request reads only what was added since.
type sentState struct {
	mu    sync.Mutex
	files map[string]*sentScan
}

type sentScan struct {
	next  int64
	tools map[string]*herdrtranscript.Item
	sent  map[string]bool
}

// sentLimit is the most a sent file may be; a card for a bigger one says
// it cannot be opened here.
const sentLimit = 512 << 20

// sentChunk is how much of a session sentIn parses at a time.
const sentChunk = 8 << 20

func (s *Service) sentFile(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if s.Transcript == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return httpx.ErrDefer
	}
	q, ok := paneQuery(r)
	if !ok {
		return httpx.ErrDefer
	}
	p := expandHome(q["path"])
	if p == "" || !filepath.IsAbs(p) || strings.ContainsRune(p, 0) {
		text(w, r, http.StatusBadRequest, "absolute path required")
		return nil
	}
	p = filepath.Clean(p)
	tpath, format, _, code, found, err := s.Transcript(r.Context(), q["pane"])
	if err != nil || !found {
		return httpx.ErrDefer
	}
	// Every format the chat draws: the phone shows a send's picture for
	// any of them, and an agy pane's (Antigravity's) were refused here, so
	// they stayed grey placeholders.
	if code != "" || !chatFormat(format) {
		end(w, http.StatusNotFound)
		return nil
	}
	s.chatInit()
	sent, err := s.sentIn(&herdrtranscript.Transcript{Path: tpath, Format: format, Images: s.chat.images})
	if err != nil {
		return httpx.ErrDefer
	}
	if !sent[p] {
		text(w, r, http.StatusNotFound, "not a file this pane's agent sent")
		return nil
	}
	f, err := os.Open(p)
	if err != nil {
		end(w, http.StatusNotFound)
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		end(w, http.StatusNotFound)
		return nil
	}
	if st.Size() > sentLimit {
		text(w, r, http.StatusRequestEntityTooLarge, "too large to open here")
		return nil
	}
	h := w.Header()
	httpx.Common(h)
	typ := mime.TypeByExtension(strings.ToLower(filepath.Ext(p)))
	if typ == "" {
		typ = "application/octet-stream"
	}
	h.Set("Content-Type", typ)
	h.Set("Content-Disposition", "inline; filename*=UTF-8''"+url.PathEscape(filepath.Base(p)))
	h.Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, filepath.Base(p), st.ModTime(), f)
	return nil
}

// sentIn is every file the transcript's finished, successful shell calls
// sent, reading only what was written since the last request.
func (s *Service) sentIn(t *herdrtranscript.Transcript) (map[string]bool, error) {
	s.sent.mu.Lock()
	defer s.sent.mu.Unlock()
	if s.sent.files == nil {
		s.sent.files = map[string]*sentScan{}
	}
	sc := s.sent.files[t.Path]
	if st, err := os.Stat(t.Path); err != nil {
		return nil, err
	} else if sc == nil || st.Size() < sc.next {
		sc = &sentScan{tools: map[string]*herdrtranscript.Item{}, sent: map[string]bool{}}
		s.sent.files[t.Path] = sc
	}
	var head []*herdrtranscript.Item
	if sc.next == 0 {
		// What the chat shows before the file's first line (agy's
		// history, kept in its db).
		var err error
		if head, err = t.Head(); err != nil {
			return nil, err
		}
	}
	add := func(it *herdrtranscript.Item) {
		if it == nil || it.Tool == nil || !it.Tool.Done() || it.Tool.IsError() || it.Tool.Name() != "Bash" {
			return
		}
		for _, f := range SentFiles(it.Tool.Command()) {
			sc.sent[f] = true
		}
	}
	// A call's result can land in a later read than the call; the calls
	// answered are let go.
	settle := func() {
		for id, it := range sc.tools {
			if it.Tool != nil && it.Tool.Done() {
				add(it)
				delete(sc.tools, id)
			}
		}
	}
	for _, it := range head {
		add(it)
	}
	// A stretch at a time: the first read of a long session (gigabytes of
	// Claude Code lines) held the whole file, its items and every call in
	// it at once.
	next, err := t.ReadFromEach(sc.next, sc.tools, sentChunk, func(items []*herdrtranscript.Item) {
		for _, it := range items {
			add(it)
		}
		settle()
	})
	if err != nil {
		return nil, err
	}
	sc.next = next
	settle()
	return sc.sent, nil
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if h := home(); h != "" {
			return filepath.Join(h, p[2:])
		}
	}
	return p
}

// SentFiles is the files a shell command sends the user with
// `alma send file|photo|widget …`: absolute paths, in order. It reads a command
// as hdcSentFiles does on the desktop and as the phones do.
func SentFiles(cmd string) []string {
	if !strings.Contains(cmd, "send") {
		return nil
	}
	words := shellWords(cmd)
	var out []string
	for i := 0; i+2 < len(words); i++ {
		w := words[i]
		if (w != "alma" && !strings.HasSuffix(w, "/alma")) || words[i+1] != "send" {
			continue
		}
		if i > 0 { // a command, not a word of another's
			switch words[i-1] {
			case "&&", "||", ";", "|":
			default:
				continue
			}
		}
		switch words[i+2] {
		case "file", "document", "doc", "photo", "image", "audio", "music", "video", "widget":
		default:
			continue
		}
		for j := i + 3; j < len(words); j++ {
			a := words[j]
			if a == "&&" || a == "||" || a == ";" || a == "|" {
				break
			}
			if a == "--chat" || a == "--thread" || a == "--text" {
				j++
				continue
			}
			a = expandHome(a)
			if filepath.IsAbs(a) {
				out = append(out, filepath.Clean(a))
			}
			break
		}
	}
	return out
}

// shellWords splits a command line as a shell would its words: quotes
// and backslashes, with && || ; | and newlines words of their own.
func shellWords(s string) []string {
	var words []string
	var b strings.Builder
	in := false
	flush := func() {
		if in {
			words = append(words, b.String())
			b.Reset()
			in = false
		}
	}
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == '\'':
			in = true
			for i++; i < len(rs) && rs[i] != '\''; i++ {
				b.WriteRune(rs[i])
			}
		case r == '"':
			in = true
			for i++; i < len(rs) && rs[i] != '"'; i++ {
				if rs[i] == '\\' && i+1 < len(rs) && strings.ContainsRune("\"\\$`", rs[i+1]) {
					i++
				}
				b.WriteRune(rs[i])
			}
		case r == '\\' && i+1 < len(rs):
			i++
			if rs[i] != '\n' {
				in = true
				b.WriteRune(rs[i])
			}
		case r == ' ' || r == '\t':
			flush()
		case r == '\n' || r == ';':
			flush()
			words = append(words, ";")
		case r == '&' || r == '|':
			flush()
			op := string(r)
			if i+1 < len(rs) && rs[i+1] == r {
				op += string(r)
				i++
			}
			words = append(words, op)
		default:
			in = true
			b.WriteRune(r)
		}
	}
	flush()
	return words
}
