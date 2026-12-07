package secdesk

import (
	"bytes"
	"errors"
	"testing"
)

func TestFramesRoundTrip(t *testing.T) {
	var b bytes.Buffer
	if err := WriteRequest(&b, OpGrab, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if err := WriteReply(&b, []byte("ok"), nil); err != nil {
		t.Fatal(err)
	}
	if err := WriteReply(&b, nil, ErrNotSecure); err != nil {
		t.Fatal(err)
	}
	op, body, err := ReadRequest(&b)
	if err != nil || op != OpGrab || !bytes.Equal(body, []byte{1, 2, 3}) {
		t.Fatalf("request: %d %v %v", op, body, err)
	}
	if body, err := ReadReply(&b); err != nil || string(body) != "ok" {
		t.Fatalf("reply: %q %v", body, err)
	}
	_, err = ReadReply(&b)
	var remote *ErrRemote
	if !errors.As(err, &remote) || remote.Msg != ErrNotSecure.Error() {
		t.Fatalf("error reply: %v", err)
	}
}

func TestFrameLengthIsChecked(t *testing.T) {
	// A zero or huge length must not allocate or hang.
	for _, hdr := range [][]byte{{0, 0, 0, 0}, {0xff, 0xff, 0xff, 0xff}} {
		if _, _, err := ReadRequest(bytes.NewReader(hdr)); err == nil {
			t.Fatalf("length %v accepted", hdr)
		}
	}
}

func TestGrabRequest(t *testing.T) {
	g := GrabRequest{Rect: Rect{-1920, 0, 0, 1080}, W: 960, H: 540, Cursor: true}
	got, err := DecodeGrab(g.Encode())
	if err != nil || got != g {
		t.Fatalf("%+v %v", got, err)
	}
	for _, bad := range []GrabRequest{
		{Rect: Rect{0, 0, 100, 100}, W: 0, H: 10},
		{Rect: Rect{0, 0, 0, 100}, W: 10, H: 10},
		{Rect: Rect{0, 0, 100, 100}, W: 100000, H: 100000},
	} {
		if _, err := DecodeGrab(bad.Encode()); err == nil {
			t.Fatalf("%+v accepted", bad)
		}
	}
	if _, err := DecodeGrab([]byte{1, 2}); err == nil {
		t.Fatal("short grab accepted")
	}
}

func TestState(t *testing.T) {
	s := State{Locked: true, Secure: true, Desktop: "Winlogon"}
	if got, err := DecodeState(s.Encode()); err != nil || got != s {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := DecodeState([]byte{1}); err == nil {
		t.Fatal("short state accepted")
	}
}

func TestInput(t *testing.T) {
	raw := make([]byte, 3*InputSize)
	raw[0], raw[len(raw)-1] = 1, 9
	got, n, err := DecodeInput(EncodeInput(raw, 3))
	if err != nil || n != 3 || !bytes.Equal(got, raw) {
		t.Fatalf("%d %v", n, err)
	}
	// The count must match the bytes: the agent hands them to SendInput.
	if _, _, err := DecodeInput(EncodeInput(raw, 4)); err == nil {
		t.Fatal("count larger than the bytes accepted")
	}
	if _, _, err := DecodeInput(EncodeInput(nil, 0)); err == nil {
		t.Fatal("empty input accepted")
	}
}
