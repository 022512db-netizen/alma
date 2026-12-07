package herdr

import (
	"reflect"
	"testing"
)

func TestZ4AVEncoderOrder(t *testing.T) {
	got := z4AVEncoderOrder("", false)
	want := []string{"h264_nvenc", "h264_amf", "h264_v4l2m2m", "libx264", "libopenh264"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("default order = %v, want %v", got, want)
	}

	gotNoHW := z4AVEncoderOrder("", true)
	wantNoHW := []string{"libx264", "libopenh264"}
	if !reflect.DeepEqual(gotNoHW, wantNoHW) {
		t.Fatalf("noHW order = %v, want %v", gotNoHW, wantNoHW)
	}

	gotOpen := z4AVEncoderOrder("libopenh264", false)
	if !reflect.DeepEqual(gotOpen, []string{"libopenh264"}) {
		t.Fatalf("libopenh264 override = %v", gotOpen)
	}

	gotCustom := z4AVEncoderOrder("libx264", false)
	if gotCustom[0] != "libx264" || len(gotCustom) != 5 {
		t.Fatalf("custom override = %v", gotCustom)
	}
}
