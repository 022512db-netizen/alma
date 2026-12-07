package herdr

// z4AVEncoderOrder returns the ABI-safe libavcodec H.264 encoder probe order
// on Linux. Hardware encoders listed here accept software AV_PIX_FMT_YUV420P
// frames directly through purego AVOptions without touching AVCodecContext's
// version-dependent private struct layout (unlike h264_vaapi, which requires
// setting AVCodecContext->hw_frames_ctx directly).
func z4AVEncoderOrder(override string, noHW bool) []string {
	if override == "libopenh264" {
		return []string{"libopenh264"}
	}
	var base []string
	if noHW {
		base = []string{"libx264", "libopenh264"}
	} else {
		base = []string{"h264_nvenc", "h264_amf", "h264_v4l2m2m", "libx264", "libopenh264"}
	}
	if override == "" {
		return base
	}
	out := make([]string, 0, len(base)+1)
	out = append(out, override)
	for _, name := range base {
		if name != override {
			out = append(out, name)
		}
	}
	return out
}

func z4AVSupportsHighProfile(name string) bool {
	switch name {
	case "h264_nvenc", "h264_amf", "libx264":
		return true
	default:
		return false
	}
}
