package app

import (
	"encoding/binary"
	"errors"
	"unsafe"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// Minimal Wayland wire protocol constants for wl_display, wl_registry, wl_shm,
// wl_shm_pool, wl_buffer, wl_output, zwlr_screencopy_manager_v1, and
// zwlr_screencopy_frame_v1. Pure Go, zero CGO.
const (
	wlDisplayID uint32 = 1

	// wl_display requests & events
	wlDisplayReqSync        uint16 = 0
	wlDisplayReqGetRegistry uint16 = 1
	wlDisplayEvError        uint16 = 0
	wlDisplayEvDeleteID     uint16 = 1

	// wl_callback events
	wlCallbackEvDone uint16 = 0

	// wl_registry requests & events
	wlRegistryReqBind        uint16 = 0
	wlRegistryEvGlobal       uint16 = 0
	wlRegistryEvGlobalRemove uint16 = 1

	// wl_shm requests & events
	wlShmReqCreatePool uint16 = 0
	wlShmEvFormat      uint16 = 0

	// wl_shm_pool requests
	wlShmPoolReqCreateBuffer uint16 = 0
	wlShmPoolReqDestroy      uint16 = 1

	// wl_buffer requests & events
	wlBufferReqDestroy uint16 = 0
	wlBufferEvRelease  uint16 = 0

	// wl_output events (v4 includes name & description)
	wlOutputEvGeometry    uint16 = 0
	wlOutputEvMode        uint16 = 1
	wlOutputEvDone        uint16 = 2
	wlOutputEvScale       uint16 = 3
	wlOutputEvName        uint16 = 4
	wlOutputEvDescription uint16 = 5

	// zwlr_screencopy_manager_v1 requests
	wlScreencopyMgrReqCaptureOutput uint16 = 0
	wlScreencopyMgrReqDestroy       uint16 = 2

	// zwlr_screencopy_frame_v1 requests & events
	wlScreencopyFrameReqCopy           uint16 = 0
	wlScreencopyFrameReqDestroy        uint16 = 1
	wlScreencopyFrameReqCopyWithDamage uint16 = 2
	wlScreencopyFrameEvBuffer          uint16 = 0
	wlScreencopyFrameEvFlags           uint16 = 1
	wlScreencopyFrameEvReady           uint16 = 2
	wlScreencopyFrameEvFailed          uint16 = 3
	wlScreencopyFrameEvDamage          uint16 = 4
	wlScreencopyFrameEvLinuxDmabuf     uint16 = 5
	wlScreencopyFrameEvBufferDone      uint16 = 6

	wlScreencopyFlagYInvert uint32 = 1

	// wl_shm pixel formats (little-endian memory byte orders noted in slwlBlitToRGBA).
	wlShmFormatARGB8888 uint32 = 0
	wlShmFormatXRGB8888 uint32 = 1
	wlShmFormatABGR8888 uint32 = 0x34324241 // 'AB24'
	wlShmFormatXBGR8888 uint32 = 0x34324258 // 'XB24'
	wlShmFormatRGBA8888 uint32 = 0x34324152 // 'RA24'
	wlShmFormatRGBX8888 uint32 = 0x34325852 // 'RX24'
	wlShmFormatBGRA8888 uint32 = 0x34324142 // 'BA24'
	wlShmFormatBGRX8888 uint32 = 0x34325842 // 'BX24'
)

type wlMsg struct {
	obj     uint32
	opcode  uint16
	payload []byte
}

func wlAlign4(n int) int { return (n + 3) &^ 3 }

func wlAppendU32(b []byte, v uint32) []byte { return binary.LittleEndian.AppendUint32(b, v) }
func wlAppendI32(b []byte, v int32) []byte  { return binary.LittleEndian.AppendUint32(b, uint32(v)) }

func wlAppendStr(b []byte, s string) []byte {
	n := len(s) + 1
	b = wlAppendU32(b, uint32(n))
	b = append(b, s...)
	b = append(b, 0)
	for pad := wlAlign4(n) - n; pad > 0; pad-- {
		b = append(b, 0)
	}
	return b
}

func wlEncodeMsg(obj uint32, opcode uint16, payload []byte) []byte {
	size := 8 + len(payload)
	out := make([]byte, size)
	binary.LittleEndian.PutUint32(out[0:4], obj)
	binary.LittleEndian.PutUint32(out[4:8], (uint32(size)<<16)|uint32(opcode))
	copy(out[8:], payload)
	return out
}

func wlDecodeMsg(buf []byte) (msg wlMsg, consumed int, ok bool, err error) {
	if len(buf) < 8 {
		return wlMsg{}, 0, false, nil
	}
	obj := binary.LittleEndian.Uint32(buf[0:4])
	sizeOp := binary.LittleEndian.Uint32(buf[4:8])
	size := int(sizeOp >> 16)
	opcode := uint16(sizeOp & 0xFFFF)
	if size < 8 || size%4 != 0 {
		return wlMsg{}, 0, false, errors.New("wayland: invalid message header size")
	}
	if len(buf) < size {
		return wlMsg{}, 0, false, nil
	}
	return wlMsg{obj: obj, opcode: opcode, payload: buf[8:size]}, size, true, nil
}

func wlReadU32(p []byte, off int) (uint32, int, bool) {
	if off+4 > len(p) {
		return 0, off, false
	}
	return binary.LittleEndian.Uint32(p[off : off+4]), off + 4, true
}

func wlReadI32(p []byte, off int) (int32, int, bool) {
	u, next, ok := wlReadU32(p, off)
	return int32(u), next, ok
}

func wlReadStr(p []byte, off int) (string, int, bool) {
	n, off, ok := wlReadU32(p, off)
	if !ok || n == 0 {
		return "", off, false
	}
	aligned := wlAlign4(int(n))
	if off+aligned > len(p) {
		return "", off, false
	}
	s := string(p[off : off+int(n)-1])
	return s, off + aligned, true
}

// wlShmFormatSupported returns true for 32-bit packed RGB/BGR formats that
// slwlBlitToRGBA converts directly without external libraries.
func wlShmFormatSupported(format uint32) bool {
	switch format {
	case wlShmFormatXRGB8888, wlShmFormatARGB8888,
		wlShmFormatXBGR8888, wlShmFormatABGR8888,
		wlShmFormatRGBX8888, wlShmFormatRGBA8888,
		wlShmFormatBGRX8888, wlShmFormatBGRA8888:
		return true
	default:
		return false
	}
}

// wlShmFormatRank prefers XRGB/ARGB (native on almost all wlroots compositors).
func wlShmFormatRank(format uint32) int {
	switch format {
	case wlShmFormatXRGB8888:
		return 8
	case wlShmFormatARGB8888:
		return 7
	case wlShmFormatXBGR8888:
		return 6
	case wlShmFormatABGR8888:
		return 5
	case wlShmFormatBGRX8888:
		return 4
	case wlShmFormatBGRA8888:
		return 3
	case wlShmFormatRGBX8888:
		return 2
	case wlShmFormatRGBA8888:
		return 1
	default:
		return 0
	}
}

// wlPixelRGB extracts opaque (r, g, b) from a 4-byte little-endian wl_shm pixel.
func wlPixelRGB(src []byte, off int, format uint32) (r, g, b byte) {
	switch format {
	case wlShmFormatXRGB8888, wlShmFormatARGB8888:
		// LE memory: B, G, R, A/X
		return src[off+2], src[off+1], src[off]
	case wlShmFormatXBGR8888, wlShmFormatABGR8888:
		// LE memory: R, G, B, A/X
		return src[off], src[off+1], src[off+2]
	case wlShmFormatRGBX8888, wlShmFormatRGBA8888:
		// LE memory: A/X, B, G, R
		return src[off+3], src[off+2], src[off+1]
	case wlShmFormatBGRX8888, wlShmFormatBGRA8888:
		// LE memory: A/X, R, G, B
		return src[off+1], src[off+2], src[off+3]
	default:
		return src[off+2], src[off+1], src[off]
	}
}

// slwlBlitToRGBA converts a wl_shm buffer into opaque tightly-packed RGBA
// (dstStride = dstW*4), applying optional vertical flip (yInvert) and bilinear
// scaling when dstW×dstH differs from srcW×srcH.
func slwlBlitToRGBA(dst []byte, dstW, dstH int, src []byte, srcW, srcH, srcStride int, format uint32, yInvert bool) bool {
	if dstW <= 0 || dstH <= 0 || srcW <= 0 || srcH <= 0 || srcStride < srcW*4 {
		return false
	}
	if len(dst) < dstW*dstH*4 || len(src) < (srcH-1)*srcStride+srcW*4 {
		return false
	}
	if !wlShmFormatSupported(format) {
		return false
	}
	// In bands of rows on several cores: a 4K or 5K screen scaled on one
	// core took most of each frame's time (Discord: bits).
	herdr.Z4Bands(dstW, dstH, func(r0, r1 int) {
		slwlBlitRows(dst, dstW, dstH, src, srcW, srcH, srcStride, format, yInvert, r0, r1)
	})
	return true
}

// slwlBlitRows is slwlBlitToRGBA for destination rows [r0,r1).
func slwlBlitRows(dst []byte, dstW, dstH int, src []byte, srcW, srcH, srcStride int, format uint32, yInvert bool, r0, r1 int) {
	if srcW == dstW && srcH == dstH {
		for y := r0; y < r1; y++ {
			sy := y
			if yInvert {
				sy = srcH - 1 - y
			}
			sRow := src[sy*srcStride : sy*srcStride+srcW*4]
			dRow := dst[y*dstW*4 : (y+1)*dstW*4]
			switch format {
			case wlShmFormatXRGB8888, wlShmFormatARGB8888:
				for i := 0; i < len(dRow); i += 4 {
					dRow[i], dRow[i+1], dRow[i+2], dRow[i+3] = sRow[i+2], sRow[i+1], sRow[i], 255
				}
			case wlShmFormatXBGR8888, wlShmFormatABGR8888:
				for i := 0; i < len(dRow); i += 4 {
					dRow[i], dRow[i+1], dRow[i+2], dRow[i+3] = sRow[i], sRow[i+1], sRow[i+2], 255
				}
			default:
				for i := 0; i < len(dRow); i += 4 {
					r, g, b := wlPixelRGB(sRow, i, format)
					dRow[i], dRow[i+1], dRow[i+2], dRow[i+3] = r, g, b, 255
				}
			}
		}
		return
	}

	// Fixed-point 16.16 bilinear scaling for crisp downscaling without allocations.
	xScale := (uint64(srcW) << 16) / uint64(dstW)
	yScale := (uint64(srcH) << 16) / uint64(dstH)
	for dy := r0; dy < r1; dy++ {
		syFP := uint64(dy)*yScale + (yScale >> 1)
		if syFP > (1 << 15) {
			syFP -= 1 << 15
		} else {
			syFP = 0
		}
		sy0 := int(syFP >> 16)
		fy := uint32((syFP >> 8) & 0xFF)
		if sy0 >= srcH-1 {
			sy0 = srcH - 1
			fy = 0
		}
		sy1 := sy0 + 1
		if sy1 >= srcH {
			sy1 = srcH - 1
		}
		ry0, ry1 := sy0, sy1
		if yInvert {
			ry0 = srcH - 1 - sy0
			ry1 = srcH - 1 - sy1
		}
		row0 := src[ry0*srcStride : ry0*srcStride+srcW*4]
		row1 := src[ry1*srcStride : ry1*srcStride+srcW*4]
		dRow := dst[dy*dstW*4 : (dy+1)*dstW*4]
		ify := 256 - fy
		for dx := 0; dx < dstW; dx++ {
			sxFP := uint64(dx)*xScale + (xScale >> 1)
			if sxFP > (1 << 15) {
				sxFP -= 1 << 15
			} else {
				sxFP = 0
			}
			sx0 := int(sxFP >> 16)
			fx := uint32((sxFP >> 8) & 0xFF)
			if sx0 >= srcW-1 {
				sx0 = srcW - 1
				fx = 0
			}
			sx1 := sx0 + 1
			if sx1 >= srcW {
				sx1 = srcW - 1
			}
			ifx := 256 - fx
			r00, g00, b00 := wlPixelRGB(row0, sx0*4, format)
			r10, g10, b10 := wlPixelRGB(row0, sx1*4, format)
			r01, g01, b01 := wlPixelRGB(row1, sx0*4, format)
			r11, g11, b11 := wlPixelRGB(row1, sx1*4, format)
			w00 := ifx * ify
			w10 := fx * ify
			w01 := ifx * fy
			w11 := fx * fy
			di := dx * 4
			dRow[di] = byte((uint32(r00)*w00 + uint32(r10)*w10 + uint32(r01)*w01 + uint32(r11)*w11 + 32768) >> 16)
			dRow[di+1] = byte((uint32(g00)*w00 + uint32(g10)*w10 + uint32(g01)*w01 + uint32(g11)*w11 + 32768) >> 16)
			dRow[di+2] = byte((uint32(b00)*w00 + uint32(b10)*w10 + uint32(b01)*w01 + uint32(b11)*w11 + 32768) >> 16)
			dRow[di+3] = 255
		}
	}
}

// slwlSameBytes compares two equal-length buffers a 64-bit word at a time.
func slwlSameBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	n := len(a) / 8
	if n > 0 {
		wa := unsafe.Slice((*uint64)(unsafe.Pointer(unsafe.SliceData(a))), n)
		wb := unsafe.Slice((*uint64)(unsafe.Pointer(unsafe.SliceData(b))), n)
		for i := range wa {
			if wa[i] != wb[i] {
				return false
			}
		}
	}
	for i := n * 8; i < len(a); i++ {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
