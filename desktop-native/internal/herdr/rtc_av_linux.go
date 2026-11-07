//go:build linux

package herdr

// H.264 decoding with ffmpeg's libavcodec, through purego (no cgo): the
// system's libavcodec.so.* (any ABI from ffmpeg 4 to 8) is dlopened on
// first use; without it RTCVideoSupported is false and the screens keep
// the socket's JPEG stills. Access units go in as Annex B; the 4:2:0
// pictures come out into the frames' RGBA buffers. Only AVPacket's
// data/size and AVFrame's leading fields are touched, whose offsets have
// not moved since ffmpeg 4.

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

var rtcAV struct {
	once sync.Once
	err  error

	findDecoder   func(id int32) uintptr
	allocContext  func(codec uintptr) uintptr
	open2         func(ctx, codec, opts uintptr) int32
	freeContext   func(ctx *uintptr)
	sendPacket    uintptr // the per-frame calls go through SyscallN,
	receiveFrame  uintptr // which allocates nothing
	frameUnref    uintptr
	packetAlloc   func() uintptr
	packetFree    func(pkt *uintptr)
	frameAlloc    func() uintptr
	frameFree     func(frame *uintptr)
	optSet        func(obj uintptr, name, val string, flags int32) int32
	logSetLevel   func(level int32)
	codec         uintptr
	averrorEAGAIN int32
}

func init() { rtcNewDecoder = rtcNewAV }

func rtcLoadAV() error {
	rtcAV.once.Do(func() {
		var lib uintptr
		for _, name := range []string{"libavcodec.so.62", "libavcodec.so.61", "libavcodec.so.60", "libavcodec.so.59", "libavcodec.so.58", "libavcodec.so"} {
			if h, err := purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_LOCAL); err == nil {
				lib = h
				break
			}
		}
		if lib == 0 {
			rtcAV.err = fmt.Errorf("libavcodec not found")
			return
		}
		v := &rtcAV
		// libavutil's functions are looked up through libavcodec's handle,
		// so they come from the libavutil it was linked against.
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
		reg(&v.findDecoder, "avcodec_find_decoder")
		reg(&v.allocContext, "avcodec_alloc_context3")
		reg(&v.open2, "avcodec_open2")
		reg(&v.freeContext, "avcodec_free_context")
		raw := func(p *uintptr, name string) {
			if v.err == nil {
				*p, v.err = purego.Dlsym(lib, name)
			}
		}
		raw(&v.sendPacket, "avcodec_send_packet")
		raw(&v.receiveFrame, "avcodec_receive_frame")
		raw(&v.frameUnref, "av_frame_unref")
		reg(&v.packetAlloc, "av_packet_alloc")
		reg(&v.packetFree, "av_packet_free")
		reg(&v.frameAlloc, "av_frame_alloc")
		reg(&v.frameFree, "av_frame_free")
		reg(&v.optSet, "av_opt_set")
		reg(&v.logSetLevel, "av_log_set_level")
		if v.err != nil {
			return
		}
		v.logSetLevel(-8) // AV_LOG_QUIET: no warnings about the stream on stderr
		if v.codec = v.findDecoder(27 /* AV_CODEC_ID_H264 */); v.codec == 0 {
			v.err = fmt.Errorf("libavcodec has no H.264 decoder")
		}
		v.averrorEAGAIN = -11 // AVERROR(EAGAIN) on Linux
	})
	return rtcAV.err
}

// AVPacket: buf, pts, dts, then data and size.
const (
	rtcAVPacketData = 24
	rtcAVPacketSize = 32
)

// AVFrame: data[8], linesize[8], extended_data, width, height,
// nb_samples, format.
type rtcAVFrameHead struct {
	data     [8]uintptr
	linesize [8]int32
	extended uintptr
	width    int32
	height   int32
	samples  int32
	format   int32
}

type rtcAVDecoder struct {
	ctx, pkt, frame uintptr
	decoded         bool
	yuv             rtcYUV420
}

func rtcNewAV() (rtcDecoder, error) {
	if err := rtcLoadAV(); err != nil {
		return nil, err
	}
	v := &rtcAV
	d := &rtcAVDecoder{}
	if d.ctx = v.allocContext(v.codec); d.ctx == 0 {
		return nil, fmt.Errorf("avcodec_alloc_context3 failed")
	}
	// One thread and low delay: each access unit's picture comes out of
	// the call that decodes it, not frames later.
	v.optSet(d.ctx, "threads", "1", 0)
	v.optSet(d.ctx, "flags", "+low_delay", 0)
	if st := v.open2(d.ctx, v.codec, 0); st < 0 {
		v.freeContext(&d.ctx)
		return nil, fmt.Errorf("avcodec_open2: %d", st)
	}
	d.pkt, d.frame = v.packetAlloc(), v.frameAlloc()
	if d.pkt == 0 || d.frame == 0 {
		d.Close()
		return nil, fmt.Errorf("av_packet_alloc/av_frame_alloc failed")
	}
	return d, nil
}

func (d *rtcAVDecoder) Decode(au []byte, frames *rtcFrames) error {
	if len(au) == 0 {
		return nil
	}
	v := &rtcAV
	pkt := rtcCPtr(d.pkt)
	*(*uintptr)(unsafe.Add(pkt, rtcAVPacketData)) = uintptr(unsafe.Pointer(&au[0]))
	*(*int32)(unsafe.Add(pkt, rtcAVPacketSize)) = int32(len(au))
	// The packet is not reference-counted, so libavcodec copies it.
	r, _, _ := purego.SyscallN(v.sendPacket, d.ctx, d.pkt)
	st := int32(r)
	*(*uintptr)(unsafe.Add(pkt, rtcAVPacketData)) = 0
	*(*int32)(unsafe.Add(pkt, rtcAVPacketSize)) = 0
	if st < 0 && st != v.averrorEAGAIN {
		if !d.decoded {
			return errRTCNeedKey
		}
		return fmt.Errorf("avcodec_send_packet: %d", st)
	}
	got := false
	for {
		if r, _, _ := purego.SyscallN(v.receiveFrame, d.ctx, d.frame); int32(r) < 0 {
			break
		}
		if d.output(frames) {
			got = true
		}
		purego.SyscallN(v.frameUnref, d.frame)
	}
	if !got && !d.decoded {
		return errRTCNeedKey
	}
	return nil
}

// output converts the frame in d.frame; false for a format it can't show.
func (d *rtcAVDecoder) output(frames *rtcFrames) bool {
	f := (*rtcAVFrameHead)(rtcCPtr(d.frame))
	w, h := int(f.width), int(f.height)
	if w <= 0 || h <= 0 || f.data[0] == 0 || f.data[1] == 0 {
		return false
	}
	p := &d.yuv
	p.w, p.h = w, h
	ch := (h + 1) / 2
	plane := func(i int, rows int) []byte {
		return unsafe.Slice((*byte)(rtcCPtr(f.data[i])), int(f.linesize[i])*rows)
	}
	switch f.format {
	case 0, 12: // AV_PIX_FMT_YUV420P, AV_PIX_FMT_YUVJ420P
		if f.data[2] == 0 {
			return false
		}
		p.y, p.u, p.v = plane(0, h), plane(1, ch), plane(2, ch)
		p.yStride, p.uvStride, p.uvStep = int(f.linesize[0]), int(f.linesize[1]), 1
		p.full = f.format == 12
	case 23: // AV_PIX_FMT_NV12
		uv := plane(1, ch)
		p.y, p.u, p.v = plane(0, h), uv, uv[1:]
		p.yStride, p.uvStride, p.uvStep = int(f.linesize[0]), int(f.linesize[1]), 2
		p.full = false
	default:
		return false
	}
	rtcYUVToRGBA(frames.back(w, h), p)
	p.y, p.u, p.v = nil, nil, nil
	frames.publish()
	d.decoded = true
	return true
}

func (d *rtcAVDecoder) Close() {
	v := &rtcAV
	if d.frame != 0 {
		v.frameFree(&d.frame)
	}
	if d.pkt != 0 {
		v.packetFree(&d.pkt)
	}
	if d.ctx != 0 {
		v.freeContext(&d.ctx)
	}
}
