//go:build linux

package herdr

// H.264 encoding with ffmpeg's libavcodec, through purego (no cgo), as
// rtc_av_linux.go decodes: libx264 (veryfast, zerolatency: no B-frames,
// no lookahead), else libopenh264 (Constrained Baseline only). The
// context is set up through AVOptions, never its struct; of AVFrame only
// the leading fields, pict_type and pts are touched, and of AVPacket
// data, size and flags, whose offsets have not moved since ffmpeg 4
// (pict_type moved up once key_frame went, in libavutil 60).

import (
	"errors"
	"fmt"
	"image"
	"os"
	"strconv"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

var z4AVE struct {
	once sync.Once
	err  error

	findEncoder  func(name string) uintptr
	allocContext func(codec uintptr) uintptr
	open2        func(ctx, codec, opts uintptr) int32
	freeContext  func(ctx *uintptr)
	optSet       func(obj uintptr, name, val string, flags int32) int32
	sendFrame    uintptr
	recvPacket   uintptr
	packetUnref  uintptr
	packetAlloc  func() uintptr
	packetFree   func(pkt *uintptr)
	frameAlloc   func() uintptr
	frameFree    func(frame *uintptr)
	frameBuffer  func(frame uintptr, align int32) int32
	frameWrite   func(frame uintptr) int32
	utilVersion  func() uint32
	logSetLevel  func(level int32)

	codec    uintptr
	x264     bool
	pictType uintptr // AVFrame.pict_type's offset
}

// AVFrame and AVPacket offsets beyond rtc_av_linux.go's.
const (
	z4AVFramePTS    = 136
	z4AVPacketFlags = 40
)

func init() {
	z4NewH264 = z4NewAVE
	z4H264Profiles = func() []string {
		if z4LoadAVE() != nil {
			return nil
		}
		if z4AVE.x264 {
			return []string{"high", "main", "baseline"}
		}
		return []string{"baseline"}
	}
}

func z4LoadAVE() error {
	z4AVE.once.Do(func() {
		v := &z4AVE
		var lib uintptr
		for _, name := range []string{"libavcodec.so.62", "libavcodec.so.61", "libavcodec.so.60", "libavcodec.so.59", "libavcodec.so.58", "libavcodec.so"} {
			if h, err := purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_LOCAL); err == nil {
				lib = h
				break
			}
		}
		if lib == 0 {
			v.err = errors.New("libavcodec not found")
			return
		}
		reg := func(fptr any, name string) {
			if v.err != nil {
				return
			}
			p, err := purego.Dlsym(lib, name)
			if err != nil {
				v.err = err
				return
			}
			purego.RegisterFunc(fptr, p)
		}
		raw := func(p *uintptr, name string) {
			if v.err == nil {
				*p, v.err = purego.Dlsym(lib, name)
			}
		}
		reg(&v.findEncoder, "avcodec_find_encoder_by_name")
		reg(&v.allocContext, "avcodec_alloc_context3")
		reg(&v.open2, "avcodec_open2")
		reg(&v.freeContext, "avcodec_free_context")
		reg(&v.optSet, "av_opt_set")
		raw(&v.sendFrame, "avcodec_send_frame")
		raw(&v.recvPacket, "avcodec_receive_packet")
		raw(&v.packetUnref, "av_packet_unref")
		reg(&v.packetAlloc, "av_packet_alloc")
		reg(&v.packetFree, "av_packet_free")
		reg(&v.frameAlloc, "av_frame_alloc")
		reg(&v.frameFree, "av_frame_free")
		reg(&v.frameBuffer, "av_frame_get_buffer")
		reg(&v.frameWrite, "av_frame_make_writable")
		reg(&v.utilVersion, "avutil_version")
		reg(&v.logSetLevel, "av_log_set_level")
		if v.err != nil {
			return
		}
		v.logSetLevel(-8) // AV_LOG_QUIET
		// ALMA_Z4_AV_ENCODER=libopenh264 skips libx264 (for testing the
		// fallback on a machine that has both).
		if os.Getenv("ALMA_Z4_AV_ENCODER") != "libopenh264" {
			v.codec = v.findEncoder("libx264")
		}
		if v.codec != 0 {
			v.x264 = true
		} else if v.codec = v.findEncoder("libopenh264"); v.codec == 0 {
			v.err = errors.New("libavcodec has no H.264 encoder (libx264 or libopenh264)")
			return
		}
		// AVFrame: …, format, [key_frame until libavutil 60], pict_type.
		v.pictType = 124
		if v.utilVersion()>>16 >= 60 {
			v.pictType = 120
		}
	})
	return z4AVE.err
}

type z4AVEncoder struct {
	mu         sync.Mutex
	ctx        uintptr
	frame, pkt uintptr
	w, h       int
	out        Z4H264Out
	pts        int64
	bps        int
	profile    string
	want       int       // openh264: the bitrate to reopen at
	reopened   time.Time // openh264: when it last was
}

// libopenh264 takes its bitrate only when the context opens (ffmpeg's
// wrapper never calls the encoder's SetOption), so a change the estimate
// makes goes in by reopening it, which starts on a key frame: when the rate
// is this far off, no more than once per z4AVReopenGap unless it halved.
const (
	z4AVReopenRatio = 1.4
	z4AVReopenGap   = 2 * time.Second
)

func z4NewAVE(w, h int, profile string, bps int, out Z4H264Out) (Z4H264, error) {
	if err := z4LoadAVE(); err != nil {
		return nil, err
	}
	if w <= 0 || h <= 0 || w%2 != 0 || h%2 != 0 {
		return nil, fmt.Errorf("libavcodec: bad size %dx%d", w, h)
	}
	v := &z4AVE
	e := &z4AVEncoder{w: w, h: h, out: out, pts: -1, profile: profile}
	if err := e.open(bps); err != nil {
		return nil, err
	}
	e.pkt, e.frame = v.packetAlloc(), v.frameAlloc()
	if e.pkt == 0 || e.frame == 0 {
		e.Close()
		return nil, errors.New("av_packet_alloc/av_frame_alloc failed")
	}
	f := (*rtcAVFrameHead)(rtcCPtr(e.frame))
	f.width, f.height, f.format = int32(w), int32(h), 0 /* AV_PIX_FMT_YUV420P */
	if st := v.frameBuffer(e.frame, 0); st < 0 {
		e.Close()
		return nil, fmt.Errorf("av_frame_get_buffer: %d", st)
	}
	return e, nil
}

// open makes and opens the codec context at bps.
func (e *z4AVEncoder) open(bps int) error {
	v := &z4AVE
	w, h, profile := e.w, e.h, e.profile
	if e.ctx = v.allocContext(v.codec); e.ctx == 0 {
		return errors.New("avcodec_alloc_context3 failed")
	}
	e.want, e.reopened = 0, time.Now()
	set := func(name, val string) { v.optSet(e.ctx, name, val, 1 /* AV_OPT_SEARCH_CHILDREN */) }
	set("video_size", strconv.Itoa(w)+"x"+strconv.Itoa(h))
	set("pixel_format", "yuv420p")
	// z4ToYUV writes BT.601 video range; tag VUI so >720p decoders don't guess BT.709.
	set("color_range", "tv")
	set("colorspace", "smpte170m")
	// A 30 fps time base; pictures come at most that often.
	set("time_base", "1/30")
	set("bf", "0")
	set("g", "600")
	e.rate(bps)
	if v.x264 {
		set("preset", "veryfast")
		set("tune", "zerolatency")
		if profile == "high" || profile == "main" || profile == "baseline" {
			set("profile", profile)
		}
		set("forced-idr", "1")
	} else {
		set("allow_skip_frames", "0")
	}
	if st := v.open2(e.ctx, v.codec, 0); st < 0 {
		v.freeContext(&e.ctx)
		return fmt.Errorf("avcodec_open2: %d", st)
	}
	return nil
}

// rate sets the bitrate options (read again by libx264 on every frame).
func (e *z4AVEncoder) rate(bps int) {
	if bps <= 0 {
		return
	}
	v := &z4AVE
	e.bps = bps
	b := strconv.Itoa(bps)
	v.optSet(e.ctx, "b", b, 0)
	v.optSet(e.ctx, "maxrate", b, 0)
	v.optSet(e.ctx, "bufsize", b, 0)
}

func (e *z4AVEncoder) SetBitrate(bps int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ctx == 0 || bps <= 0 || bps == e.bps {
		return
	}
	if z4AVE.x264 {
		e.rate(bps)
		return
	}
	e.want = bps // taken up by Encode, when worth a reopen
}

// z4AVReopenDue says whether an openh264 context at cur should reopen at
// want, last reopened since ago.
func z4AVReopenDue(cur, want int, since time.Duration) bool {
	if want <= 0 || cur <= 0 {
		return false
	}
	r := float64(want) / float64(cur)
	if r <= 0.5 {
		return true // congestion: right away
	}
	return (r >= z4AVReopenRatio || r <= 1/z4AVReopenRatio) && since >= z4AVReopenGap
}

func (e *z4AVEncoder) Encode(img *image.RGBA, ts time.Duration, key bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	v := &z4AVE
	if e.ctx == 0 {
		return errors.New("libavcodec: closed")
	}
	if img.Rect.Dx() < e.w || img.Rect.Dy() < e.h {
		return fmt.Errorf("libavcodec: picture %v smaller than %dx%d", img.Rect, e.w, e.h)
	}
	if !v.x264 && z4AVReopenDue(e.bps, e.want, time.Since(e.reopened)) {
		want := e.want
		v.freeContext(&e.ctx)
		if err := e.open(want); err != nil {
			return err
		}
		key = true // a new context starts on one anyway
	}
	if st := v.frameWrite(e.frame); st < 0 {
		return fmt.Errorf("av_frame_make_writable: %d", st)
	}
	f := (*rtcAVFrameHead)(rtcCPtr(e.frame))
	ch := e.h / 2
	plane := func(i, rows int) []byte {
		return unsafe.Slice((*byte)(rtcCPtr(f.data[i])), int(f.linesize[i])*rows)
	}
	z4ToYUV(img, e.w, e.h, plane(0, e.h), int(f.linesize[0]), plane(1, ch), plane(2, ch), int(f.linesize[1]), 1)
	pts := max(e.pts+1, int64(ts*30/time.Second))
	e.pts = pts
	base := rtcCPtr(e.frame)
	*(*int64)(unsafe.Add(base, z4AVFramePTS)) = pts
	pict := int32(0) // AV_PICTURE_TYPE_NONE: the encoder's choice
	if key {
		pict = 1 // AV_PICTURE_TYPE_I
	}
	*(*int32)(unsafe.Add(base, v.pictType)) = pict
	if r, _, _ := purego.SyscallN(v.sendFrame, e.ctx, e.frame); int32(r) < 0 {
		return fmt.Errorf("avcodec_send_frame: %d", int32(r))
	}
	for {
		if r, _, _ := purego.SyscallN(v.recvPacket, e.ctx, e.pkt); int32(r) < 0 {
			return nil
		}
		pkt := rtcCPtr(e.pkt)
		data := *(*uintptr)(unsafe.Add(pkt, rtcAVPacketData))
		size := *(*int32)(unsafe.Add(pkt, rtcAVPacketSize))
		flags := *(*int32)(unsafe.Add(pkt, z4AVPacketFlags))
		if data != 0 && size > 0 {
			au := append([]byte(nil), unsafe.Slice((*byte)(rtcCPtr(data)), size)...)
			e.out(au, flags&1 != 0 || z4IsIDR(au))
		}
		purego.SyscallN(v.packetUnref, e.pkt)
	}
}

func (e *z4AVEncoder) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	v := &z4AVE
	if e.frame != 0 {
		v.frameFree(&e.frame)
	}
	if e.pkt != 0 {
		v.packetFree(&e.pkt)
	}
	if e.ctx != 0 {
		v.freeContext(&e.ctx)
	}
}
