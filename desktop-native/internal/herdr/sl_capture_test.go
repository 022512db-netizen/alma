package herdr

import (
	"strings"
	"testing"
)

func TestZ4MungeOpusReplacesFmtp(t *testing.T) {
	in := "v=0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=rtpmap:111 opus/48000/2\r\na=fmtp:111 minptime=10;stereo=0;useinbandfec=1;maxaveragebitrate=32000\r\n"
	got := Z4MungeOpus(in)
	want := "a=fmtp:111 minptime=10;useinbandfec=1;stereo=1;sprop-stereo=1;maxaveragebitrate=128000\r\n"
	if !strings.Contains(got, want) {
		t.Fatalf("got %q", got)
	}
	if strings.Count(got, "a=fmtp:111") != 1 || !strings.HasSuffix(got, "\r\n") || strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\n") {
		t.Fatalf("lines broken: %q", got)
	}
}

func TestZ4MungeOpusInsertsFmtp(t *testing.T) {
	in := "m=audio 9 RTP 109\na=rtpmap:109 OPUS/48000/2\na=sendonly\n"
	got := Z4MungeOpus(in)
	want := "a=rtpmap:109 OPUS/48000/2\na=fmtp:109 stereo=1;sprop-stereo=1;maxaveragebitrate=128000\na=sendonly\n"
	if !strings.Contains(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestZ4MungeOpusWithoutOpus(t *testing.T) {
	in := "m=video 9 RTP 96\r\na=rtpmap:96 H264/90000\r\na=fmtp:96 profile-level-id=42e01f\r\n"
	if got := Z4MungeOpus(in); got != in {
		t.Fatalf("changed: %q", got)
	}
}

func TestZ4RTCDefaults(t *testing.T) {
	o := z4RTCDefaults(Z4RTCOptions{})
	if o.MaxBitrate != z4RTCMaxBitrate || o.MinBitrate != z4RTCMinBitrate || o.StartBitrate != z4RTCStartBitrate || o.MaxW != z4RTCMaxW || o.MaxH != z4RTCMaxH {
		t.Fatalf("defaults %+v", o)
	}
	// screen-live's numbers stand as given.
	o = z4RTCDefaults(Z4RTCOptions{MaxBitrate: 12_000_000, StartBitrate: 4_000_000, MinBitrate: 1_000_000, MaxW: 2560, MaxH: 2560})
	if o.MaxBitrate != 12_000_000 || o.StartBitrate != 4_000_000 || o.MinBitrate != 1_000_000 || o.MaxW != 2560 {
		t.Fatalf("given %+v", o)
	}
	// The start is kept between min and max.
	o = z4RTCDefaults(Z4RTCOptions{MaxBitrate: 2_000_000, StartBitrate: 9_000_000, MinBitrate: 3_000_000})
	if o.MinBitrate != 2_000_000 || o.StartBitrate != 2_000_000 {
		t.Fatalf("clamped %+v", o)
	}
}

func TestSlParseSource(t *testing.T) {
	for id, want := range map[string][3]uint32{
		"screen:69734208:0": {69734208, 0, 1},
		"screen:0:0":        {0, 0, 1},
		"window:4242:0":     {0, 4242, 1},
		"window:0:0":        {0, 0, 0},
		"screen":            {0, 0, 0},
		"tab:3:0":           {0, 0, 0},
		"screen:x:0":        {0, 0, 0},
	} {
		d, w, ok := SlParseSource(id)
		okN := uint32(0)
		if ok {
			okN = 1
		}
		if [3]uint32{d, w, okN} != want {
			t.Errorf("%s: %d %d %v", id, d, w, ok)
		}
	}
}

// TestSlShowsCursor: only an explicit false leaves the Mac's cursor out
// of the picture; a server that never sends the field keeps it in.
func TestSlShowsCursor(t *testing.T) {
	no, yes := false, true
	if !SlShowsCursor(nil) || !SlShowsCursor(&yes) || SlShowsCursor(&no) {
		t.Fatal("SlShowsCursor")
	}
}

func TestSlFitEven(t *testing.T) {
	for _, c := range []struct {
		w, h   float64
		mw, mh int
		ew, eh int
	}{
		{3024, 1964, 2560, 2560, 2560, 1662},
		{1920, 1080, 2560, 2560, 1920, 1080},
		{1001, 501, 2560, 2560, 1000, 500},
		{5120, 2880, 1280, 1280, 1280, 720},
	} {
		w, h := slFit(c.w, c.h, c.mw, c.mh)
		if w != c.ew || h != c.eh {
			t.Errorf("%vx%v in %dx%d: %dx%d, want %dx%d", c.w, c.h, c.mw, c.mh, w, h, c.ew, c.eh)
		}
	}
}
