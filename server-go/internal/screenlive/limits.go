package screenlive

import (
	"math"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// limits.go is electron/screen-video-limits.ts and grabCaptureParams
// (screen-live.ts): how big, how fast and how sharp the picture is for a
// viewer that says how big it shows it and which preset it wants.

const (
	videoMaxEdge        = 2560
	videoMaxBitrate     = 12_000_000
	videoStartBitrate   = 4_000_000
	videoMinBitrate     = 1_000_000
	videoMinShort       = 360
	videoCapLong        = 3840
	videoCapShort       = 2160
	videoSnap           = 1.04
	videoBackgroundFPS  = 5
	handedRTCMaxWidth   = 1920
	handedRTCQuality    = 0.8
	handedRTCQualitySh  = 0.92
	jpegMaxWidth        = 1280
	jpegQuality         = 0.55
	jpegRTCMaxWidth     = 1920
	jpegRTCQuality      = 0.88
	jpegRTCHDMaxWidth   = 2560
	jpegRTCHDQuality    = 0.92
	jpegRTCNativeWidth  = 3840
	jpegRTCNativeQualty = 0.95
)

// VideoView is the picture's size on the viewer.
type VideoView struct{ W, H float64 }

// VideoQuality is the viewer's preset; a field is set when Has* is.
type VideoQuality struct {
	FPS, Kbps, MaxShort          float64
	HasFPS, HasKbps, HasMaxShort bool
	// Hold: the viewer chose this picture to stay sharp (a fixed quality,
	// Discord: Axel Burks): a slow link costs frames, not pixels.
	Hold bool
}

// VideoLimits are the video's limits.
type VideoLimits struct {
	Edge, FPS                            float64
	MaxBitrate, StartBitrate, MinBitrate float64
}

func finitePos(v any) (float64, bool) {
	n, ok := v.(float64)
	return n, ok && !math.IsNaN(n) && !math.IsInf(n, 0) && n > 0
}

// ParseVideoView is parseVideoView.
func ParseVideoView(v any) *VideoView {
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil
	}
	w, okW := finitePos(o.Val("w"))
	h, okH := finitePos(o.Val("h"))
	if !okW || !okH {
		return nil
	}
	return &VideoView{jsRound(w), jsRound(h)}
}

// ParseVideoQuality is parseVideoQuality.
func ParseVideoQuality(v any) *VideoQuality {
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil
	}
	var q VideoQuality
	if fps, ok := finitePos(o.Val("fps")); ok {
		q.FPS, q.HasFPS = math.Min(120, math.Max(1, jsRound(fps))), true
	}
	if kbps, ok := finitePos(o.Val("kbps")); ok {
		q.Kbps, q.HasKbps = math.Min(50_000, math.Max(300, jsRound(kbps))), true
	}
	if ms, ok := o.Val("maxShort").(float64); ok && !math.IsNaN(ms) && !math.IsInf(ms, 0) && ms >= 0 {
		if ms == 0 {
			q.MaxShort = 0
		} else {
			q.MaxShort = math.Max(videoMinShort, jsRound(ms))
		}
		q.HasMaxShort = true
	}
	if !q.HasFPS && !q.HasKbps && !q.HasMaxShort {
		return nil
	}
	q.Hold = o.Val("hold") == true
	return &q
}

// Limits is videoLimits: the video's limits for a source of srcW×srcH
// pixels shown to a viewer; with neither view nor quality, the fixed ones.
func Limits(srcW, srcH float64, view *VideoView, q *VideoQuality, background bool) VideoLimits {
	long := math.Max(math.Max(srcW, srcH), 2)
	short := math.Max(math.Min(srcW, srcH), 2)
	var edge float64
	if view == nil && q == nil {
		edge = math.Min(videoMaxEdge, jsRound(long))
	} else {
		shortCap := math.Inf(1)
		if q != nil && q.HasMaxShort && q.MaxShort != 0 {
			shortCap = q.MaxShort
		}
		if view != nil {
			shown := short * math.Min(view.W/srcW, view.H/srcH)
			shortCap = math.Min(shortCap, math.Max(videoMinShort, math.Ceil(shown)))
		}
		scale := math.Min(math.Min(1, shortCap/short), math.Min(videoCapLong/long, videoCapShort/short))
		if scale*videoSnap >= 1 && long <= videoCapLong && short <= videoCapShort {
			scale = 1
		}
		edge = jsRound(long * scale)
	}
	maxBitrate := float64(videoMaxBitrate)
	if q != nil && q.HasKbps && q.Kbps != 0 {
		maxBitrate = q.Kbps * 1000
	}
	fps := 30.0
	if background {
		fps = videoBackgroundFPS
	} else if q != nil && q.HasFPS {
		fps = q.FPS
	}
	l := VideoLimits{
		Edge:         math.Max(2, edge),
		FPS:          fps,
		MaxBitrate:   maxBitrate,
		StartBitrate: math.Min(videoStartBitrate, maxBitrate),
		MinBitrate:   math.Min(videoMinBitrate, jsRound(maxBitrate/2)),
	}
	if q != nil && q.Hold && !background {
		// A held picture: the estimate may not take the rate below half
		// the preset's, where the picture went soft.
		l.MinBitrate = jsRound(maxBitrate / 2)
		l.StartBitrate = math.Max(l.StartBitrate, l.MinBitrate)
	}
	return l
}

// ViewerFrameWidth is viewerFrameWidth: the widest picture the viewer's
// size and preset leave room for (+Inf: the viewer says neither).
func ViewerFrameWidth(srcW, srcH float64, view *VideoView, q *VideoQuality) float64 {
	if view == nil && q == nil {
		return math.Inf(1)
	}
	if !(srcW > 0) || !(srcH > 0) {
		return math.Inf(1)
	}
	l := Limits(srcW, srcH, view, q, false)
	return math.Max(2, jsRound(l.Edge*srcW/math.Max(srcW, srcH)))
}

// HandedRTCFrame is handedRtcFrame: the width and JPEG quality of a picture
// handed to the bridge once WebRTC carries it.
func HandedRTCFrame(viewerWidth float64, q *VideoQuality) (maxWidth, quality float64) {
	maxWidth = math.Min(handedRTCMaxWidth, viewerWidth)
	if q != nil {
		maxWidth = viewerWidth
	}
	sharp := q != nil && (!q.HasMaxShort || q.MaxShort == 0 || q.MaxShort >= 1440)
	if math.IsInf(maxWidth, 0) || math.IsNaN(maxWidth) {
		maxWidth = handedRTCMaxWidth
	}
	if sharp {
		return maxWidth, handedRTCQualitySh
	}
	return maxWidth, handedRTCQuality
}

// GrabParams is grabCaptureParams' input.
type GrabParams struct {
	RTCConnected bool
	Tier         FlowTier
	ViewerWidth  float64
	Preset       *VideoQuality
	LegacyCaps   bool
}

// GrabCaptureParams is grabCaptureParams: the capture width and quality of
// a screenshot-fed picture (the helper's JPEG on a Mac).
func GrabCaptureParams(p GrabParams) (maxWidth, quality float64) {
	tierW, tierQ := float64(p.Tier.MaxWidth), p.Tier.Quality
	if p.LegacyCaps {
		if p.RTCConnected {
			return math.Min(jpegRTCMaxWidth, p.ViewerWidth), 0.8
		}
		return math.Min(math.Min(jpegMaxWidth, tierW), p.ViewerWidth), math.Min(jpegQuality, tierQ)
	}
	has := p.Preset != nil && p.Preset.HasMaxShort
	var maxShort float64
	if has {
		maxShort = p.Preset.MaxShort
	}
	if p.RTCConnected {
		switch {
		case has && maxShort == 0:
			return math.Min(jpegRTCNativeWidth, p.ViewerWidth), jpegRTCNativeQualty
		case has && maxShort >= 1440:
			return math.Min(jpegRTCHDMaxWidth, p.ViewerWidth), jpegRTCHDQuality
		}
		return math.Min(jpegRTCMaxWidth, p.ViewerWidth), jpegRTCQuality
	}
	// The tier steps down on a slow link; a held preset keeps its size and
	// the flow sends fewer pictures instead.
	if has && (tierW >= jpegMaxWidth || p.Preset.Hold) {
		switch {
		case maxShort == 0:
			return math.Min(2560, p.ViewerWidth), 0.85
		case maxShort >= 1440:
			return math.Min(1920, p.ViewerWidth), 0.78
		case maxShort >= 1080:
			return math.Min(1600, p.ViewerWidth), 0.7
		}
	}
	return math.Min(math.Min(jpegMaxWidth, tierW), p.ViewerWidth), math.Min(jpegQuality, tierQ)
}
