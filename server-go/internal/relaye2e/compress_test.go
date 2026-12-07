package relaye2e

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestCompressInnerFrameRoundTrip(t *testing.T) {
	big := `{"type":"snapshot","items":[` + strings.Repeat(`{"id":"1","text":"hello remote relay world"},`, 80) + `{"id":"end"}]}`
	f := jsonx.NewObject()
	f.Set("t", "wmsg")
	f.Set("id", "w1")
	f.Set("s", big)

	plain := EncodeInnerFrameWith(f, true, false)
	packed := EncodeInnerFrameWith(f, true, true)
	if len(packed) >= len(plain)/3 {
		t.Fatalf("expected strong compression: plain=%d packed=%d", len(plain), len(packed))
	}
	if packed[0] != 0 {
		t.Fatalf("expected binary marker 0x00, got %#x", packed[0])
	}
	headLen := binary.BigEndian.Uint32(packed[1:5])
	if !bytes.Contains(packed[5:5+headLen], []byte(`"z":1`)) {
		t.Fatalf("expected z:1 in header, got %s", packed[5:5+headLen])
	}
	got, err := DecodeInnerFrame(packed)
	if err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if got.Val("s") != big {
		t.Fatalf("round-trip mismatch: got len %d want len %d", len(got.Val("s").(string)), len(big))
	}
	if _, hasZ := got.Get("z"); hasZ {
		t.Fatalf("expected z stripped after decode")
	}
}

func TestCompressSkipsSmallAndJPEGFrames(t *testing.T) {
	small := jsonx.NewObject()
	small.Set("t", "wmsg")
	small.Set("id", "w1")
	small.Set("s", strings.Repeat("a", 500))
	if bytes.Contains(EncodeInnerFrameWith(small, true, true), []byte(`"z":1`)) {
		t.Fatal("small payload should not be compressed")
	}

	jpeg := jsonx.NewObject()
	jpeg.Set("t", "wmsg")
	jpeg.Set("id", "w1")
	jpeg.Set("s", `{"type":"frame","data":"`+strings.Repeat("A", 4096)+`"}`)
	if bytes.Contains(EncodeInnerFrameWith(jpeg, true, true), []byte(`"z":1`)) {
		t.Fatal("already-compressed JPEG frame should skip deflate")
	}
}

func TestInflateRejectsOversizedBomb(t *testing.T) {
	var zbuf bytes.Buffer
	w, err := flate.NewWriter(&zbuf, flate.BestSpeed)
	if err != nil {
		t.Fatal(err)
	}
	chunk := make([]byte, 1<<20)
	for range 65 {
		if _, err := w.Write(chunk); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	head := []byte(`{"t":"wmsg","id":"w1","$":"s","z":1}`)
	frame := make([]byte, 5+len(head)+zbuf.Len())
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(head)))
	copy(frame[5:], head)
	copy(frame[5+len(head):], zbuf.Bytes())
	if _, err := DecodeInnerFrame(frame); err == nil {
		t.Fatal("expected error for >64MiB decompressed frame")
	}
}

func TestSessionNegotiatesCompression(t *testing.T) {
	var initSess, respSess *Session
	initReady, respReady := false, false
	var got string
	initSess = NewSession(Options{
		Role:           Initiator,
		Code:           "test-code-1234",
		CompressFrames: true,
		Send:           func(data []byte, text bool) { respSess.OnMessage(data, text) },
		OnReady:        func() { initReady = true },
		OnFrame:        func(f *jsonx.Object) { got, _ = f.Val("s").(string) },
		OnError:        func(msg string) { t.Fatalf("init err: %s", msg) },
	})
	respSess = NewSession(Options{
		Role:           Responder,
		Code:           "test-code-1234",
		CompressFrames: true,
		Send:           func(data []byte, text bool) { initSess.OnMessage(data, text) },
		OnReady:        func() { respReady = true },
		OnFrame:        func(*jsonx.Object) {},
		OnError:        func(msg string) { t.Fatalf("resp err: %s", msg) },
	})
	initSess.Start()
	if !initReady || !respReady {
		t.Fatalf("expected both ready: init=%v resp=%v", initReady, respReady)
	}
	if !initSess.UsesCompression() || !respSess.UsesCompression() {
		t.Fatalf("expected compression negotiated: init=%v resp=%v", initSess.UsesCompression(), respSess.UsesCompression())
	}
	msg := strings.Repeat(`{"delta":"token"}`, 150)
	f := jsonx.NewObject()
	f.Set("t", "wmsg")
	f.Set("id", "w1")
	f.Set("s", msg)
	respSess.SendFrame(f)
	if got != msg {
		t.Fatalf("mismatch after encrypted compressed send: len %d vs %d", len(got), len(msg))
	}
}
