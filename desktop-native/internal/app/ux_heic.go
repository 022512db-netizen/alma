package app

// ux_heic: an iPhone photo attaches and shows (after T3Code #38188, HEIC
// previews decoded under the desktop CSP). Go's decoders read PNG, JPEG,
// GIF, WebP, BMP and TIFF; a HEIC or AVIF file dropped, picked or pasted
// into the composer failed with "Failed to attach", and one already in a
// message read "Failed to load". On macOS such an image now goes through
// sips, which reads whatever ImageIO reads, to a JPEG: that is what is
// uploaded (as image/jpeg, a type every provider takes) and drawn.

import (
	"bytes"
	"context"
	"errors"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// imgDecodable: Go's registered decoders read it.
func imgDecodable(b []byte) bool {
	_, _, err := image.DecodeConfig(bytes.NewReader(b))
	return err == nil
}

// osTranscodeJPEG converts an image Go cannot read to a JPEG with the
// system's own decoder; an error where there is none.
func osTranscodeJPEG(b []byte) ([]byte, error) {
	if runtime.GOOS != "darwin" {
		return nil, errors.New("no system image decoder")
	}
	dir, err := os.MkdirTemp("", "alma-img-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "in"), filepath.Join(dir, "out.jpg")
	if err := os.WriteFile(in, b, 0o600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, "/usr/bin/sips", "-s", "format", "jpeg", "-s", "formatOptions", "85", in, "--out", out).Run(); err != nil {
		return nil, err
	}
	j, err := os.ReadFile(out)
	if err != nil || !imgDecodable(j) {
		return nil, errors.New("system image decoder gave no JPEG")
	}
	return j, nil
}
