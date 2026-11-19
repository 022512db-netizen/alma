//go:build contract

package contract

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// B99: voice capsules — POST /api/voice-notes and
// POST /api/threads/:threadId/send-voice. What each answer holds, file
// names masked where the bytes come from a converter, is in
// testdata/voice_b99.golden (written by a node run).

var b99CacheURL = regexp.MustCompile(`^/api/gallery/cache/attachment-[0-9a-f]{16}\.(m4a|mp3|wav|ogg|webm|bin)$`)

// b99Wav is a 16-bit mono 8 kHz WAV of a 440 Hz tone that swells, ms long.
func b99Wav(ms int) []byte {
	const rate = 8000
	n := rate * ms / 1000
	var data bytes.Buffer
	for i := range n {
		amp := 0.05 + 0.9*float64(i)/float64(n)
		binary.Write(&data, binary.LittleEndian, int16(amp*32000*math.Sin(2*math.Pi*440*float64(i)/rate)))
	}
	var b bytes.Buffer
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+data.Len()))
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(rate), uint32(rate * 2), uint16(2), uint16(16)} {
		binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(data.Len()))
	b.Write(data.Bytes())
	return b.Bytes()
}

func b99Hash(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])[:16]
}

// b99Line is a voice answer as a golden line: the url checked and masked
// unless its name is known (the bytes were kept as they came).
func b99Line(t *testing.T, label string, v map[string]any, keptBytes []byte) string {
	t.Helper()
	u := str(v["url"])
	if !b99CacheURL.MatchString(u) {
		t.Fatalf("%s: url %q", label, u)
	}
	cp := map[string]any{}
	for k, x := range v {
		cp[k] = x
	}
	if keptBytes != nil {
		if want := "/api/gallery/cache/attachment-" + b99Hash(keptBytes) + filepath.Ext(u); u != want {
			t.Fatalf("%s: url %q, want %q", label, u, want)
		}
	} else {
		cp["url"] = "<converted>" + filepath.Ext(u)
	}
	b, _ := json.Marshal(cp)
	return label + " " + string(b)
}

func TestCtVoiceB99(t *testing.T) {
	c := newClient(t)
	var lines []string
	add := func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) }

	// route: POST /api/voice-notes
	add("empty %v", mcRaw(t, "POST", "/api/voice-notes", "audio/mp4", nil, nil).Want(400).Obj())
	add("json %v", mcRaw(t, "POST", "/api/voice-notes", "application/json", []byte(`{"a":1}`), nil).Want(400).Obj())

	wav := b99Wav(500)
	v := mcRaw(t, "POST", "/api/voice-notes", "audio/wav", wav, nil).Want(200).Obj()
	// A WAV becomes .m4a when a converter takes it: the golden's machine
	// (mac1/mac2: no ffmpeg, afconvert gives no m4a for it) keeps the WAV;
	// with ffmpeg on PATH (ubuntu-wsl's WSL) both servers convert it.
	// That case must be m4a and is recorded as the golden's line.
	wavLine := b99Line(t, "wav", v, nil)
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		if v["mediaType"] != "audio/mp4" || !strings.HasSuffix(str(v["url"]), ".m4a") {
			t.Fatalf("wav with ffmpeg on PATH: %v, want audio/mp4 .m4a", v)
		}
		wavLine = strings.Replace(strings.Replace(wavLine, `"mediaType":"audio/mp4"`, `"mediaType":"audio/wav"`, 1), `\u003cconverted\u003e.m4a`, `\u003cconverted\u003e.wav`, 1)
	}
	lines = append(lines, wavLine)
	// 50 levels a second, at most 64 bars: 25 for half a second.
	if len(v["waveform"].([]any)) != 25 || v["durationMs"] != float64(500) {
		t.Fatalf("wav analysis: %v", v)
	}

	mp3 := []byte("ID3\x03\x00\x00\x00\x00\x00\x00ct-not-really-mp3-bytes")
	v = mcRaw(t, "POST", "/api/voice-notes", "application/octet-stream", mp3, map[string]string{"X-Alma-Filename": "dir%2Fct%20clip.MP3"}).Want(200).Obj()
	lines = append(lines, b99Line(t, "mp3", v, mp3))
	served := c.get(str(v["url"])).Want(200)
	if !bytes.Equal(served.Body, mp3) {
		t.Fatalf("served %d bytes", len(served.Body))
	}
	again := mcRaw(t, "POST", "/api/voice-notes", "audio/mpeg", mp3, map[string]string{"X-Alma-Filename": "%E0%A4%A"}).Want(200).Obj()
	lines = append(lines, b99Line(t, "mp3-by-type", again, mp3))

	ogg := []byte("OggS-ct-garbage")
	v = mcRaw(t, "POST", "/api/voice-notes", "audio/ogg; codecs=opus", ogg, nil).Want(200).Obj()
	lines = append(lines, b99Line(t, "ogg", v, ogg))
	v = mcRaw(t, "POST", "/api/voice-notes", "", []byte("ct-untyped"), map[string]string{"X-Alma-Filename": "note.webm"}).Want(200).Obj()
	lines = append(lines, b99Line(t, "untyped-webm", v, []byte("ct-untyped")))

	// route: POST /api/threads/:threadId/send-voice
	ws := wsDial(t, "/ws/threads")
	tid := str(ctThread(t, c, nil)["id"])
	path := "/api/threads/" + esc(tid) + "/send-voice"
	clip := t2TempFile(t, "ct-clip.mp3", mp3)
	txt := t2TempFile(t, "ct-note.txt", []byte("x"))
	add("no-thread %v", c.post("/api/threads/ct-no-such-thread/send-voice", map[string]any{"filePath": clip}).Want(404).Obj())
	add("nothing %v", c.post(path, map[string]any{}).Want(400).Obj())
	add("non-string %v", c.post(path, map[string]any{"filePath": 5, "text": 5}).Want(400).Obj())
	add("long-text %v", c.post(path, map[string]any{"text": strings.Repeat("长", 4001)}).Want(400).Obj())
	if r := c.post(path, map[string]any{"filePath": clip + ".missing"}).Want(404).Obj(); r["error"] != "File not found: "+clip+".missing" {
		t.Fatalf("missing: %v", r)
	}
	if r := c.post(path, map[string]any{"filePath": filepath.Dir(clip)}).Want(400).Obj(); r["error"] != "Not a file: "+filepath.Dir(clip) {
		t.Fatalf("dir: %v", r)
	}
	add("not-audio %v", c.post(path, map[string]any{"filePath": txt}).Want(400).Obj())
	add("stale %v", c.post(path, map[string]any{"filePath": clip, "messageId": "ct-stale"}).Want(409).Obj())
	if n := len(c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()); n != 0 {
		t.Fatalf("refusals wrote %d messages", n)
	}

	mark := ws.mark()
	r := c.post(path, map[string]any{"filePath": clip, "caption": "  ct voice  ", "messageId": " "}).Want(200).Obj()
	assertShape(t, "send-voice", r, obj{"ok": true, "messageId": "string"})
	mid := str(r["messageId"])
	// route: WS /ws/threads
	ws.waitFor(mark, 5*time.Second, "message_added voice", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "id") == mid
	})
	r = c.post(path, map[string]any{"filePath": clip}).Want(200).Obj()
	msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	if len(msgs) != 2 || dig(msgs[0], "id") != mid || dig(msgs[1], "id") != r["messageId"] {
		t.Fatalf("messages: %v", msgs)
	}
	for i, m := range msgs {
		voice, _ := dig(m, "metadata", "voice").(map[string]any)
		lines = append(lines, b99Line(t, fmt.Sprintf("row%d-voice", i), voice, mp3))
		parts, _ := json.Marshal(dig(m, "message", "parts"))
		add("row%d %s %s", i, dig(m, "message", "role"), parts)
	}
	goldenCompare(t, "voice_b99.golden", lines)
}
