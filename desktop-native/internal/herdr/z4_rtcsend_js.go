package herdr

import (
	"errors"
	"image"
	"time"

	"github.com/pion/webrtc/v4"
)

// The browser build sends no video of its own: Z4RTCAvailable is false, so
// every caller stays on the screen-over-WebSocket path. The types match
// z4_rtcsend.go.

type Z4RTCHandlers struct {
	Offer   func(sdp string)
	ICE     func(candidate webrtc.ICECandidateInit)
	State   func(state string)
	Input   func(text string)
	Log     func(msg string)
	Stats   func(Z4RTCLive)
	Refresh func()
	TooBig  func(long int)
}

type Z4RTCOptions struct {
	MaxBitrate, StartBitrate, MinBitrate int
	MaxW, MaxH                           int
	Audio                                bool
	FPS                                  int
	HEVC444                              bool
	Align16                              bool
}

type Z4RTCLimits struct {
	MaxBitrate int
	MaxW, MaxH int
	FPS        int
}

type Z4RTCLive struct {
	Width           int    `json:"width"`
	Height          int    `json:"height"`
	FPS             int    `json:"fps"`
	Kbps            int    `json:"kbps"`
	TargetKbps      int    `json:"targetKbps"`
	QP              int    `json:"qp"`
	RTTMs           int    `json:"rttMs"`
	Codec           string `json:"codec"`
	Profile         string `json:"profile"`
	Encoder         string `json:"encoder"`
	Path            string `json:"path"`
	Limit           string `json:"limit"`
	Refreshes       int    `json:"refreshes"`
	CaptureAgeMs    int    `json:"captureAgeMs,omitempty"`
	CaptureRestarts int    `json:"captureRestarts,omitempty"`
	Frames          int    `json:"frames"`
}

// build sends no screen of its own.

const (
	z4RTCMaxW    = 2560
	z4RTCMaxH    = 1600
	z4RTCCeiling = 50_000_000
)

// Z4NativeFrame is a picture in the OS's own form (see z4_rtcsend.go).
type Z4NativeFrame interface {
	Size() (w, h int)
	Retain()
	Release()
}

type Z4RTCSend struct{}

func Z4RTCAvailable() bool { return false }

func Z4NewRTCSendWith(any, bool, Z4RTCOptions, Z4RTCHandlers) (*Z4RTCSend, error) {
	return nil, errors.New("WebRTC video is not available in the browser")
}

func (s *Z4RTCSend) Answer(string)                   {}
func (s *Z4RTCSend) AddICE(any)                      {}
func (s *Z4RTCSend) Frame(image.Image)               {}
func (s *Z4RTCSend) FrameNative(Z4NativeFrame)       {}
func (s *Z4RTCSend) HasAudio() bool                  { return false }
func (s *Z4RTCSend) SendAudio([]byte, time.Duration) {}
func (s *Z4RTCSend) Close()                          {}
func (s *Z4RTCSend) SetLimits(Z4RTCLimits)           {}
func (s *Z4RTCSend) ForceKeyframe()                  {}
func (s *Z4RTCSend) Forget()                         {}
func (s *Z4RTCSend) SetViewerHidden(bool)            {}
