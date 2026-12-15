package app

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/api"
)

type safariTestCookie struct {
	version    uint32
	flags      uint32
	hasPort    uint32
	port       uint16
	domain     string
	name       string
	path       string
	value      string
	comment    string
	commentURL string
	expiration float64
	creation   float64
	tail       []byte
}

func buildSafariCookieRecord(c safariTestCookie) []byte {
	var body bytes.Buffer
	base := uint32(safariCookieMinSize)

	if c.hasPort != 0 {
		var pbuf [2]byte
		binary.LittleEndian.PutUint16(pbuf[:], c.port)
		body.Write(pbuf[:])
	}

	var commentOff, commentURLOff uint32
	if c.comment != "" {
		commentOff = base + uint32(body.Len())
		body.WriteString(c.comment)
		body.WriteByte(0)
	}
	if c.commentURL != "" {
		commentURLOff = base + uint32(body.Len())
		body.WriteString(c.commentURL)
		body.WriteByte(0)
	}

	urlOff := base + uint32(body.Len())
	body.WriteString(c.domain)
	body.WriteByte(0)

	nameOff := base + uint32(body.Len())
	body.WriteString(c.name)
	body.WriteByte(0)

	pathOff := base + uint32(body.Len())
	body.WriteString(c.path)
	body.WriteByte(0)

	valOff := base + uint32(body.Len())
	body.WriteString(c.value)
	body.WriteByte(0)

	if len(c.tail) > 0 {
		body.Write(c.tail)
	}

	totalSize := base + uint32(body.Len())
	rec := make([]byte, safariCookieMinSize, totalSize)
	binary.LittleEndian.PutUint32(rec[0:4], totalSize)
	binary.LittleEndian.PutUint32(rec[4:8], c.version)
	binary.LittleEndian.PutUint32(rec[8:12], c.flags)
	binary.LittleEndian.PutUint32(rec[12:16], c.hasPort)
	binary.LittleEndian.PutUint32(rec[16:20], urlOff)
	binary.LittleEndian.PutUint32(rec[20:24], nameOff)
	binary.LittleEndian.PutUint32(rec[24:28], pathOff)
	binary.LittleEndian.PutUint32(rec[28:32], valOff)
	binary.LittleEndian.PutUint32(rec[32:36], commentOff)
	binary.LittleEndian.PutUint32(rec[36:40], commentURLOff)
	binary.LittleEndian.PutUint64(rec[40:48], math.Float64bits(c.expiration))
	binary.LittleEndian.PutUint64(rec[48:56], math.Float64bits(c.creation))
	return append(rec, body.Bytes()...)
}

func buildSafariBinaryCookies(pages [][]safariTestCookie, footer []byte) []byte {
	builtPages := make([][]byte, len(pages))
	for pi, cookies := range pages {
		records := make([][]byte, len(cookies))
		headerLen := 8 + len(cookies)*4 + 4 // page header + numCookies + offset table + 0x00000000 trailer
		offsets := make([]uint32, len(cookies))
		cur := uint32(headerLen)
		for ci, c := range cookies {
			r := buildSafariCookieRecord(c)
			records[ci] = r
			offsets[ci] = cur
			cur += uint32(len(r))
		}
		var pbuf bytes.Buffer
		var u32 [4]byte
		binary.BigEndian.PutUint32(u32[:], safariPageHeader)
		pbuf.Write(u32[:])
		binary.LittleEndian.PutUint32(u32[:], uint32(len(cookies)))
		pbuf.Write(u32[:])
		for _, off := range offsets {
			binary.LittleEndian.PutUint32(u32[:], off)
			pbuf.Write(u32[:])
		}
		pbuf.Write([]byte{0, 0, 0, 0})
		for _, r := range records {
			pbuf.Write(r)
		}
		builtPages[pi] = pbuf.Bytes()
	}

	var out bytes.Buffer
	out.WriteString("cook")
	var u32 [4]byte
	binary.BigEndian.PutUint32(u32[:], uint32(len(builtPages)))
	out.Write(u32[:])
	for _, p := range builtPages {
		binary.BigEndian.PutUint32(u32[:], uint32(len(p)))
		out.Write(u32[:])
	}
	for _, p := range builtPages {
		out.Write(p)
	}
	out.Write(footer)
	return out.Bytes()
}

func TestSafariBinaryCookiesMultiPageParse(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	cfTime := func(ts time.Time) float64 {
		return float64(ts.Unix()) - safariEpochOffset
	}
	future1 := time.Date(2027, 6, 1, 12, 0, 0, 0, time.UTC)
	future2 := time.Date(2028, 1, 15, 0, 0, 0, 0, time.UTC)
	past := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

	raw := buildSafariBinaryCookies([][]safariTestCookie{
		{
			{
				flags:      safariFlagModern | 0x0200 | safariFlagSecure | safariFlagHTTPOnly | safariFlagSameNone,
				domain:     ".github.com",
				name:       "user_session",
				path:       "/",
				value:      "tok_abc=123+xyz%2F",
				expiration: cfTime(future1),
				creation:   cfTime(now.Add(-time.Hour)),
			},
			{
				flags:      safariFlagModern | 0x0220 | safariFlagSameLax,
				domain:     "example.com",
				name:       "prefs",
				path:       "/app",
				value:      "theme=dark&lang=zh",
				expiration: cfTime(future2),
				creation:   cfTime(now),
			},
			{
				flags:      safariFlagModern | 0x0230,
				domain:     "expired.example",
				name:       "old",
				path:       "/",
				value:      "gone",
				expiration: cfTime(past),
				creation:   cfTime(past.Add(-24 * time.Hour)),
			},
			{
				flags:      safariFlagModern | 0x0220 | safariFlagSecure | safariFlagSameStr,
				domain:     "session.example",
				name:       "sid",
				path:       "", // defaults to "/"
				value:      "live-session",
				expiration: 0, // session cookie
				creation:   cfTime(now),
			},
		},
		{}, // empty page
		{
			{
				flags:      safariFlagSecure | safariFlagHTTPOnly, // legacy flags without modern bit
				hasPort:    1,
				port:       8443,
				domain:     "port.example",
				name:       "with_extras",
				path:       "/api/v1",
				value:      "v=hello!@#",
				comment:    "ignored comment",
				commentURL: "https://port.example/info",
				expiration: cfTime(future1),
				creation:   cfTime(now),
				tail:       []byte("bplist00fakeAccessTimePayload"),
			},
			{
				flags:      0,
				domain:     "emptyval.example",
				name:       "flag",
				path:       "/",
				value:      "",
				expiration: cfTime(future1),
			},
			{
				flags:      safariFlagSecure,
				domain:     "farfuture.example",
				name:       "forever",
				path:       "/",
				value:      "1",
				expiration: 1e14, // beyond year 9999 -> clamped
			},
			{
				domain:     "nan.example",
				name:       "badexp",
				path:       "/",
				value:      "x",
				expiration: math.NaN(),
			},
			{
				domain:     "badutf8.example",
				name:       "bad",
				path:       "/",
				value:      string([]byte{0xff, 0xfe}),
				expiration: cfTime(future1),
			},
			{
				domain:     "",
				name:       "nodom",
				path:       "/",
				value:      "x",
				expiration: cfTime(future1),
			},
		},
	}, []byte{0x00, 0x00, 0x27, 0xa3, 0x07, 0x17, 0x20, 0x05, 'b', 'p', 'l', 'i', 's', 't'})

	got, err := bpParseSafariCookies(raw, now)
	if err != nil {
		t.Fatalf("bpParseSafariCookies failed: %v", err)
	}
	want := []mygo.Cookie{
		{
			Name:     "user_session",
			Value:    "tok_abc=123+xyz%2F",
			Domain:   ".github.com",
			Path:     "/",
			Expires:  future1,
			Secure:   true,
			HTTPOnly: true,
			SameSite: mygo.CookieSameSiteNone,
		},
		{
			Name:     "prefs",
			Value:    "theme=dark&lang=zh",
			Domain:   "example.com",
			Path:     "/app",
			Expires:  future2,
			Secure:   false,
			HTTPOnly: false,
			SameSite: mygo.CookieSameSiteLax,
		},
		{
			Name:     "sid",
			Value:    "live-session",
			Domain:   "session.example",
			Path:     "/",
			Expires:  time.Time{},
			Secure:   true,
			HTTPOnly: false,
			SameSite: mygo.CookieSameSiteStrict,
		},
		{
			Name:     "with_extras",
			Value:    "v=hello!@#",
			Domain:   "port.example",
			Path:     "/api/v1",
			Expires:  future1,
			Secure:   true,
			HTTPOnly: true,
			SameSite: "",
		},
		{
			Name:     "flag",
			Value:    "",
			Domain:   "emptyval.example",
			Path:     "/",
			Expires:  future1,
			Secure:   false,
			HTTPOnly: false,
			SameSite: "",
		},
		{
			Name:     "forever",
			Value:    "1",
			Domain:   "farfuture.example",
			Path:     "/",
			Expires:  time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC),
			Secure:   true,
			HTTPOnly: false,
			SameSite: "",
		},
	}

	if len(got) != len(want) {
		t.Fatalf("got %d cookies %+v, want %d", len(got), got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("cookie[%d] =\n  %+v\nwant:\n  %+v", i, got[i], want[i])
		}
	}
}

func TestSafariBinaryCookiesZeroPages(t *testing.T) {
	got, err := bpParseSafariCookies([]byte{'c', 'o', 'o', 'k', 0, 0, 0, 0}, time.Now())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got %d cookies, want 0", len(got))
	}
}

func TestSafariBinaryCookiesMalformedNeverPanics(t *testing.T) {
	validOne := buildSafariBinaryCookies([][]safariTestCookie{{
		{domain: "a.test", name: "n", path: "/", value: "v", expiration: 0},
	}}, nil)

	// Helper to clone validOne and mutate a page byte (page starts at offset 12).
	mutate := func(fn func(b []byte)) []byte {
		cp := append([]byte(nil), validOne...)
		fn(cp)
		return cp
	}

	cases := []struct {
		name string
		data []byte
	}{
		{"empty", nil},
		{"short header", []byte("coo")},
		{"bad magic", []byte{'b', 'a', 'd', '!', 0, 0, 0, 0}},
		{"huge numPages", []byte{'c', 'o', 'o', 'k', 0xff, 0xff, 0xff, 0xff}},
		{"truncated page sizes", []byte{'c', 'o', 'o', 'k', 0, 0, 0, 2, 0, 0, 0, 16}},
		{"truncated page body", []byte{'c', 'o', 'o', 'k', 0, 0, 0, 1, 0, 0, 0, 100, 0, 0, 1, 0}},
		{"short page header", []byte{'c', 'o', 'o', 'k', 0, 0, 0, 1, 0, 0, 0, 4, 0, 0, 1, 0}},
		{"bad page header", mutate(func(b []byte) { b[14] = 2 })},
		{"huge numCookies", mutate(func(b []byte) { binary.LittleEndian.PutUint32(b[16:20], 0xffffffff) })},
		{"cookie offset overlaps table", mutate(func(b []byte) { binary.LittleEndian.PutUint32(b[20:24], 8) })},
		{"cookie offset out of bounds", mutate(func(b []byte) { binary.LittleEndian.PutUint32(b[20:24], 99999) })},
		{"cookie size too small", mutate(func(b []byte) {
			co := binary.LittleEndian.Uint32(b[20:24])
			binary.LittleEndian.PutUint32(b[12+co:12+co+4], 20)
		})},
		{"cookie size exceeds page", mutate(func(b []byte) {
			co := binary.LittleEndian.Uint32(b[20:24])
			binary.LittleEndian.PutUint32(b[12+co:12+co+4], 50000)
		})},
		{"urlOffset inside header", mutate(func(b []byte) {
			co := binary.LittleEndian.Uint32(b[20:24])
			binary.LittleEndian.PutUint32(b[12+co+16:12+co+20], 12)
		})},
		{"nameOffset out of bounds", mutate(func(b []byte) {
			co := binary.LittleEndian.Uint32(b[20:24])
			binary.LittleEndian.PutUint32(b[12+co+20:12+co+24], 999)
		})},
		{"unterminated value string", mutate(func(b []byte) {
			// Replace trailing NUL byte of value with non-NUL.
			b[len(b)-1] = 'X'
		})},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := bpParseSafariCookies(tc.data, time.Now()); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestSafariReadCookiesAndDispatch(t *testing.T) {
	dir := t.TempDir()
	cookieFile := filepath.Join(dir, "Cookies.binarycookies")
	raw := buildSafariBinaryCookies([][]safariTestCookie{{
		{
			flags:      safariFlagSecure | safariFlagHTTPOnly,
			domain:     ".alma.now",
			name:       "session",
			path:       "/",
			value:      "ok-token",
			expiration: 0,
		},
	}}, nil)
	if err := os.WriteFile(cookieFile, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	// Direct file path through bpReadProfileCookies dispatch.
	got, err := bpReadProfileCookies(api.BpProfile{
		ID:          "safari:Default",
		Source:      "safari",
		AppName:     "Safari",
		ProfilePath: cookieFile,
	})
	if err != nil {
		t.Fatalf("bpReadProfileCookies(safari file) failed: %v", err)
	}
	if len(got) != 1 || got[0].Domain != ".alma.now" || got[0].Name != "session" || got[0].Value != "ok-token" || !got[0].Secure || !got[0].HTTPOnly {
		t.Fatalf("unexpected cookies: %+v", got)
	}

	// Directory path fallback.
	gotDir, err := bpReadSafariCookies(api.BpProfile{Source: "safari", ProfilePath: dir})
	if err != nil || len(gotDir) != 1 {
		t.Fatalf("bpReadSafariCookies(dir) = %+v, %v", gotDir, err)
	}

	// Permission denied yields a clear Full Disk Access message.
	if os.Getuid() != 0 {
		if err := os.Chmod(cookieFile, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(cookieFile, 0o600) })
		_, err := bpReadSafariCookies(api.BpProfile{Source: "safari", ProfilePath: cookieFile})
		if err == nil || !strings.Contains(err.Error(), "Full Disk Access") {
			t.Fatalf("expected Full Disk Access error, got: %v", err)
		}
	}
}

func TestBpScanSafariStates(t *testing.T) {
	t.Run("primary container readable", func(t *testing.T) {
		home := t.TempDir()
		primary := filepath.Join(home, "Library", "Containers", "com.apple.Safari", "Data", "Library", "Cookies", "Cookies.binarycookies")
		legacy := filepath.Join(home, "Library", "Cookies", "Cookies.binarycookies")
		for _, p := range []string{primary, legacy} {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("cook\x00\x00\x00\x00"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		got, missing := bpScanSafari(home, func(app string) bool { return app == "Safari" })
		if len(missing) != 0 {
			t.Fatalf("unexpected missing: %+v", missing)
		}
		if len(got) != 1 || got[0].ID != "safari:Default" || got[0].Source != "safari" || got[0].AppName != "Safari" || got[0].ProfilePath != primary {
			t.Fatalf("got %+v, want Safari profile at %s", got, primary)
		}
	})

	t.Run("legacy fallback readable", func(t *testing.T) {
		home := t.TempDir()
		legacy := filepath.Join(home, "Library", "Cookies", "Cookies.binarycookies")
		if err := os.MkdirAll(filepath.Dir(legacy), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(legacy, []byte("cook\x00\x00\x00\x00"), 0o600); err != nil {
			t.Fatal(err)
		}
		got, missing := bpScanSafari(home, func(string) bool { return false })
		if len(missing) != 0 || len(got) != 1 || got[0].ProfilePath != legacy {
			t.Fatalf("got %+v missing %+v, want legacy path %s", got, missing, legacy)
		}
	})

	t.Run("unreadable file reports Full Disk Access", func(t *testing.T) {
		if os.Getuid() == 0 {
			t.Skip("root reads mode-0 files")
		}
		home := t.TempDir()
		primary := filepath.Join(home, "Library", "Containers", "com.apple.Safari", "Data", "Library", "Cookies", "Cookies.binarycookies")
		if err := os.MkdirAll(filepath.Dir(primary), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(primary, []byte("cook\x00\x00\x00\x00"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(primary, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(primary, 0o600) })

		got, missing := bpScanSafari(home, func(app string) bool { return app == "Safari" })
		if len(got) != 0 {
			t.Fatalf("expected no readable profiles, got %+v", got)
		}
		if len(missing) != 1 || missing[0] != (bpMissing{AppName: "Safari", Why: bpUnreadable}) {
			t.Fatalf("missing = %+v, want Safari bpUnreadable", missing)
		}
	})

	t.Run("unreadable parent dir reports Full Disk Access", func(t *testing.T) {
		if os.Getuid() == 0 {
			t.Skip("root traverses mode-0 dirs")
		}
		home := t.TempDir()
		cookiesDir := filepath.Join(home, "Library", "Containers", "com.apple.Safari", "Data", "Library", "Cookies")
		if err := os.MkdirAll(cookiesDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(cookiesDir, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(cookiesDir, 0o755) })

		got, missing := bpScanSafari(home, func(app string) bool { return app == "Safari" })
		if len(got) != 0 || len(missing) != 1 || missing[0] != (bpMissing{AppName: "Safari", Why: bpUnreadable}) {
			t.Fatalf("got %+v missing %+v, want Safari bpUnreadable", got, missing)
		}
	})

	t.Run("missing when installed reports never opened", func(t *testing.T) {
		home := t.TempDir()
		got, missing := bpScanSafari(home, func(app string) bool { return app == "Safari" })
		if len(got) != 0 || len(missing) != 1 || missing[0] != (bpMissing{AppName: "Safari", Why: bpNeverOpened}) {
			t.Fatalf("got %+v missing %+v, want Safari bpNeverOpened", got, missing)
		}
	})

	t.Run("missing when not installed skips cleanly", func(t *testing.T) {
		home := t.TempDir()
		got, missing := bpScanSafari(home, func(string) bool { return false })
		if len(got) != 0 || len(missing) != 0 {
			t.Fatalf("got %+v missing %+v, want empty", got, missing)
		}
	})
}
