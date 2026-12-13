package turns

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A 1x1 PNG.
var riPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")

func TestPrepareImageRow(t *testing.T) {
	r := &Runner{DataDir: t.TempDir(), PublicPort: 23001}
	b64 := base64.StdEncoding.EncodeToString(riPNG)
	const name = "inline-6b7fa434f92a8b80.png" // sha256(riPNG)[:16]
	in := `{"id":"m","role":"assistant","parts":[` +
		`{"type":"file","mediaType":"image/png","filename":"a.png","url":"data:image/png;base64,` + b64 + `"},` +
		`{"type":"tool-Read","toolCallId":"c","state":"output-available","input":{"file_path":"/x/shot.png"},"output":{"is_image":true,"image_base64":"` + b64 + `","mime_type":"image/png","content":"Image"}},` +
		`{"type":"text","text":"hi"}]}`
	row := r.prepareImageRow([]byte(in))
	if row == nil {
		t.Fatal("row left to Node")
	}
	want := `{"id":"m","role":"assistant","parts":[` +
		`{"type":"file","mediaType":"image/png","filename":"a.png","url":"http://localhost:23001/api/gallery/cache/` + name + `"},` +
		`{"type":"tool-Read","toolCallId":"c","state":"output-available","input":{"file_path":"/x/shot.png"},"output":{"is_image":true,"mime_type":"image/png","content":"Image","image_cache_file":"` + name + `"}},` +
		`{"type":"text","text":"hi"}]}`
	if string(row.stored) != want {
		t.Fatalf("stored\n%s\nwant\n%s", row.stored, want)
	}
	if b, err := os.ReadFile(filepath.Join(r.DataDir, "gallery_cache", name)); err != nil || !bytes.Equal(b, riPNG) {
		t.Fatalf("cache file: %v", err)
	}
	if len(row.items) != 2 || *row.items[0].filename != "a.png" || *row.items[1].filename != "shot.png" ||
		*row.items[1].url != "http://localhost/api/gallery/cache/"+name || row.items[1].mediaType != "image/png" {
		t.Fatalf("gallery items %+v", row.items)
	}
	m, err := row.metadata(row.items[1], priorGalleryRow{})
	if err != nil || m.width.Int64 != 1 || m.height.Int64 != 1 || m.aspect.Float64 != 1 || m.filePath.String != filepath.Join(r.DataDir, "gallery_cache", name) {
		t.Fatalf("metadata %+v %v", m, err)
	}

	for _, c := range []struct{ name, in string }{
		{"pdf data url", `{"role":"assistant","parts":[{"type":"file","mediaType":"application/pdf","url":"data:application/pdf;base64,AAAA"}]}`},
		{"webp tool image", `{"role":"assistant","parts":[{"type":"tool-Read","output":{"image_base64":"` + b64 + `","mime_type":"image/webp"}}]}`},
		{"lenient base64", `{"role":"assistant","parts":[{"type":"tool-Read","output":{"image_base64":"` + b64[:21] + `","mime_type":"image/png"}}]}`},
		{"lone surrogate", `{"role":"assistant","parts":[{"type":"text","text":"\ud800"},{"type":"tool-Read","output":{"image_base64":"` + b64 + `"}}]}`},
	} {
		if r.prepareImageRow([]byte(c.in)) != nil {
			t.Errorf("%s: written in Go, want Node", c.name)
		}
	}
	t.Setenv("ALMA_NODE_ROW_IMAGES", "1")
	if rowImagesInGo() {
		t.Fatal("kill switch ignored")
	}
}

// A Read of a Windows path (the image the user attached, saved under
// attachments\) is written in Go like any other: leaving it to Node put
// every later write of a Node-less turn, the finalize too, on a Node it
// does not have, so the stored row stopped at the thinking before the Read
// and the answer gave way to it within a second (email feedback, Windows,
// 2026-12-12).
func TestPrepareImageRowWindowsReadPath(t *testing.T) {
	r := &Runner{DataDir: t.TempDir(), PublicPort: 23001}
	b64 := base64.StdEncoding.EncodeToString(riPNG)
	fp := `C:\\Users\\u\\AppData\\Roaming\\alma\\attachments\\2026-12-12\\pic.png`
	in := `{"id":"m","role":"assistant","parts":[` +
		`{"type":"reasoning","text":"look","state":"done"},` +
		`{"type":"tool-Read","toolCallId":"c","state":"output-available","input":{"file_path":"` + fp + `"},"output":{"is_image":true,"image_base64":"` + b64 + `","mime_type":"image/png","content":"Image"}},` +
		`{"type":"text","text":"red"}]}`
	row := r.prepareImageRow([]byte(in))
	if row == nil {
		t.Fatal("row left to Node")
	}
	want := "pic.png"
	if runtime.GOOS != "windows" {
		want = `C:\Users\u\AppData\Roaming\alma\attachments\2026-12-12\pic.png` // path.posix.basename
	}
	if len(row.items) != 1 || *row.items[0].filename != want {
		t.Fatalf("gallery items %+v", row.items)
	}
	if !bytes.Contains(row.stored, []byte(`{"type":"text","text":"red"}`)) {
		t.Fatalf("stored %s", row.stored)
	}
}
