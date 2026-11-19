package telegrambridge

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsImageName(t *testing.T) {
	for name, want := range map[string]bool{
		"a.jpg": true, "a.JPEG": true, "b.Png": true, "c.gif": true, "d.webp": true, "e.bmp": true,
		"a.jpg.txt": false, "file": false, "a.tiff": false, "jpg": false, "a.": false,
	} {
		if got := isImageName(name); got != want {
			t.Errorf("isImageName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestPhotoExt(t *testing.T) {
	if photoExt("https://x/file/bot1/photos/a.png") != ".png" || photoExt("https://x/a.jpg") != ".jpg" || photoExt("https://x/a.png.jpg") != ".png" {
		t.Error("photoExt is fileUrl.includes('.png')")
	}
}

func TestLargestPhotoID(t *testing.T) {
	for _, c := range []struct {
		msg         string
		id          string
		present, ok bool
	}{
		{`{}`, "", false, true},
		{`{"photo":null}`, "", false, true},
		{`{"photo":[]}`, "", false, true},
		{`{"photo":[{"file_id":"s"},{"file_id":"b"}]}`, "b", true, true},
		{`{"photo":[{"file_id":7}]}`, "", true, false},
		{`{"photo":"x"}`, "", false, false},
	} {
		id, present, ok := largestPhotoID(parseObj(t, c.msg))
		if id != c.id || present != c.present || ok != c.ok {
			t.Errorf("%s: %q %v %v, want %q %v %v", c.msg, id, present, ok, c.id, c.present, c.ok)
		}
	}
}

func TestVoiceFileID(t *testing.T) {
	for _, c := range []struct {
		msg, id string
		ok      bool
	}{
		{`{}`, "", true},
		{`{"voice":{"file_id":"v"}}`, "v", true},
		{`{"voice":{"file_id":""},"audio":{"file_id":"a"}}`, "a", true},
		{`{"audio":{"file_id":3}}`, "", false},
	} {
		id, ok := voiceFileID(parseObj(t, c.msg))
		if id != c.id || ok != c.ok {
			t.Errorf("%s: %q %v, want %q %v", c.msg, id, ok, c.id, c.ok)
		}
	}
}

// A message Go does not take goes back to Node before any download.
func TestMediaJobHandsBack(t *testing.T) {
	s := New(Config{Logf: func(string, ...any) {}})
	b := newBot(s, "ct")
	defer b.stop()
	base := `"chat":{"id":5,"type":"private"},"from":{"id":5,"first_name":"A"},"message_id":1`
	for _, c := range []string{
		`{"token":"1:x","isGroup":false,"msg":{` + base + `,"text":"hi"}}`,                                   // not media
		`{"isGroup":false,"msg":{` + base + `,"photo":[{"file_id":"p"}]}}`,                                   // no token
		`{"token":"1:x","msg":{` + base + `,"photo":[{"file_id":"p"}],"caption":7}}`,                         // caption not a string
		`{"token":"1:x","msg":{` + base + `,"document":{"file_id":"d","file_name":["x"]}}}`,                  // file_name not a string
		`{"token":"1:x","msg":{` + base + `,"video":{"file_id":"v","mime_type":1}}}`,                         // mime_type not a string
		`{"token":"1:x","msg":{` + base + `,"sticker":{"file_id":"s","set_name":{}}}}`,                       // set_name not a string
		`{"token":"1:x","replyContext":3,"msg":{` + base + `,"photo":[{"file_id":"p"}]}}`,                    // replyContext not a string
		`{"token":"1:x","msg":{"chat":{"id":5},"from":{"id":1.5},"message_id":1,"photo":[{"file_id":"p"}]}}`, // fractional id
		`{"token":"1:x","msg":{` + base + `,"media_group_id":9,"photo":[{"file_id":"p"}]}}`,                  // media_group_id not a string
	} {
		if err := b.mediaJob(parseObj(t, c)); !errors.Is(err, errMediaNode) {
			t.Errorf("%s: %v, want Node's", c, err)
		}
	}
}

func TestSafeName(t *testing.T) {
	for name, want := range map[string]bool{"notes.txt": true, "a b.PNG": true, "..": false, ".": false, "a/b": false, `a\b`: false, "x\x00": false} {
		if got := safeName(name); got != want {
			t.Errorf("safeName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestGroupMediaHandsBack(t *testing.T) {
	s := New(Config{Logf: func(string, ...any) {}})
	b := newBot(s, "ct")
	defer b.stop()
	base := `"chat":{"id":-5,"type":"group"},"from":{"id":5,"first_name":"A"},"message_id":1`
	for _, c := range []string{
		`{"msg":{` + base + `,"photo":[{"file_id":"p"}]}}`,                                    // no token
		`{"token":"1:x","msg":{` + base + `,"document":{"file_id":"d","file_name":"../x"}}}`,  // a name path.join would resolve
		`{"token":"1:x","msg":{` + base + `,"document":{"file_id":3}}}`,                       // file_id not a string
		`{"token":"1:x","msg":{` + base + `,"voice":{"file_id":""}}}`,                         // a voice with no file id
		`{"token":"1:x","msg":{` + base + `,"sticker":{"file_id":"s","emoji":1}}}`,            // emoji not a string
		`{"token":"1:x","msg":{"chat":{"id":-5.5},"message_id":1,"photo":[{"file_id":"p"}]}}`, // fractional chat id
	} {
		if _, _, err := b.groupMediaJob(parseObj(t, c)); !errors.Is(err, errMediaNode) {
			t.Errorf("%s: %v, want Node's", c, err)
		}
	}
	det := `{"token":"1:x","senderName":"A","msg":{` + base + `,`
	for c, want := range map[string]error{
		det + `"voice":{"file_id":3}}}`: errMediaNode, // file_id not a string
		det + `"text":3}}`:              errMediaNode, // text not a string
		`{"token":"1:x","msg":{` + base + `,"photo":[{"file_id":"p"}]}}`: errMediaNode, // no senderName
		det + `"photo":[{"file_id":"p"}],"caption":2}}`:                  errMediaNode, // caption not a string
		det + `"video":{"file_id":"v","mime_type":[]}}}`:                 errMediaNode, // mime_type not a string
	} {
		if err := b.detectedMediaJob(parseObj(t, c)); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", c, err, want)
		}
	}
}

func TestDetectedTextAndVoiceKillSwitch(t *testing.T) {
	t.Setenv(EnvNodeDetectedText, "1")
	s := New(Config{Logf: func(string, ...any) {}})
	b := newBot(s, "ct")
	defer b.stop()
	det := `{"token":"1:x","senderName":"A","msg":{"chat":{"id":-5,"type":"group"},"from":{"id":5,"first_name":"A"},"message_id":1,`
	for _, c := range []string{
		det + `"voice":{"file_id":"v"},"photo":[{"file_id":"p"}]}}`, // the voice branch, not the photo's
		det + `"audio":{"file_id":"a"}}}`,
		det + `"text":"hi"}}`,
		det + `"photo":[],"sticker":{"file_id":"s"}}}`, // an empty photo array is the text branch
	} {
		if err := b.detectedMediaJob(parseObj(t, c)); !errors.Is(err, errNotMedia) {
			t.Errorf("%s: %v, want the kill switch's", c, err)
		}
	}
}

func TestRecentGroupImages(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "alma", "groups", "media")
	if got := recentGroupImages(home, -7, 60_000, 1e12); got != nil {
		t.Fatalf("no dir: %v", got)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	const now = 1_700_000_100_000
	for _, n := range []string{
		"-7_photo_1700000040000.jpg",         // exactly 60 s old: kept (<=)
		"-7_photo_1700000039999.jpg",         // 1 ms too old
		"-7_photo_1700000050000.PNG",         // /i
		"-7_photo_1700000060000.x.jpeg",      // the timestamp before the first dot
		"-7_photo_1700000070000.gif",         // not jpg/jpeg/png
		"-7_photo_abc.jpg",                   // no timestamp
		"-7_photo_x_photo_1700000080000.jpg", // the first _photo_<digits>. wins: this one
		"-7_photo_1700000090000.jpg",
		"-7_photo_1700000200000.jpg",  // in the future: kept
		"-70_photo_1700000090000.jpg", // another chat
		"-7_doc_1700000090000.jpg",
		"-7_photo_1700000095000.jpKg", // not ASCII
	} {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := recentGroupImages(home, -7, 60_000, now)
	var names []string
	for _, p := range got {
		names = append(names, filepath.Base(p))
	}
	want := []string{"-7_photo_1700000050000.PNG", "-7_photo_1700000060000.x.jpeg", "-7_photo_1700000090000.jpg", "-7_photo_1700000200000.jpg", "-7_photo_x_photo_1700000080000.jpg"}
	if strings.Join(names, " ") != strings.Join(want, " ") {
		t.Errorf("got %v\nwant %v", names, want)
	}
	// U+1F600's lead surrogate (0xD83D) sorts before U+FFFF in UTF-16, after it in UTF-8.
	if !utf16Less("a\U0001F600", "a\uFFFF") || utf16Less("a\uFFFF", "a\U0001F600") {
		t.Error("utf16Less is not UTF-16 order")
	}
}
