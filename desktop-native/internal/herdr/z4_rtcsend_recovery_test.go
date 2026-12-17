package herdr

import (
	"errors"
	"image"
	"image/color"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type failingEnc struct {
	mu         sync.Mutex
	encodeErrs []error
	calls      int
	closed     bool
	out        Z4H264Out
}

func (e *failingEnc) Encode(_ *image.RGBA, _ time.Duration, key bool) error {
	e.mu.Lock()
	e.calls++
	var err error
	if len(e.encodeErrs) > 0 {
		err = e.encodeErrs[0]
		e.encodeErrs = e.encodeErrs[1:]
	}
	e.mu.Unlock()
	if err != nil {
		return err
	}
	if e.out != nil {
		e.out([]byte{0, 0, 0, 1, 0x65, 0x88}, key)
	}
	return nil
}

func (e *failingEnc) SetBitrate(int) {}
func (e *failingEnc) Close()         { e.mu.Lock(); e.closed = true; e.mu.Unlock() }

func TestZ4RTCSendEncoderFailureRecoveryAndFailState(t *testing.T) {
	// Verify dropEncoder + reportFailed + ForceKeyframe behavior cleanly without
	// depending on platform hardware encoders.
	var mu sync.Mutex
	var states []string
	var refreshed atomic.Int32
	s := &Z4RTCSend{
		h: Z4RTCHandlers{
			State:   func(st string) { mu.Lock(); states = append(states, st); mu.Unlock() },
			Refresh: func() { refreshed.Add(1) },
			Log:     func(string) {},
		},
		wake:  make(chan struct{}, 1),
		track: &z4BoundTrack{},
	}

	enc := &failingEnc{encodeErrs: []error{errors.New("VTCompressionSessionEncodeFrame: -12903")}}
	s.enc = enc
	s.encW, s.encH, s.encProf = 640, 480, "high"
	s.img = image.NewRGBA(image.Rect(0, 0, 640, 480))
	s.img.SetRGBA(0, 0, color.RGBA{255, 0, 0, 255})

	// ForceKeyframe marks dirty+key and requests capture refresh.
	s.ForceKeyframe()
	s.mu.Lock()
	if !s.key || !s.dirty {
		t.Fatalf("ForceKeyframe did not set key=%v dirty=%v", s.key, s.dirty)
	}
	s.mu.Unlock()
	deadline := time.Now().Add(time.Second)
	for refreshed.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if refreshed.Load() != 1 {
		t.Fatalf("expected 1 Refresh call, got %d", refreshed.Load())
	}

	// dropEncoder closes and clears the broken encoder so the next encode makes a new one.
	s.encMu.Lock()
	s.dropEncoder()
	s.encMu.Unlock()
	if !enc.closed {
		t.Fatal("expected broken encoder to be closed")
	}
	s.mu.Lock()
	if s.enc != nil || s.encW != 0 {
		t.Fatalf("expected encoder state cleared, got enc=%v w=%d", s.enc, s.encW)
	}
	s.mu.Unlock()

	// Consecutive nil outputs trigger resetEnc at z4NilOutReset and report failed at z4NilOutFailLimit.
	for range z4NilOutReset {
		s.out(nil, false)
	}
	s.mu.Lock()
	if !s.resetEnc {
		t.Fatal("expected resetEnc after z4NilOutReset consecutive nil outputs")
	}
	s.mu.Unlock()
	for i := z4NilOutReset; i < z4NilOutFailLimit; i++ {
		s.out(nil, false)
	}
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(states)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(states) != 1 || states[0] != "failed" {
		t.Fatalf("expected single failed state after repeated nil outputs, got %v", states)
	}
}
