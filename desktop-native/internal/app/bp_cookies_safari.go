package app

// Safari cookie discovery and Apple .binarycookies parser.
// Kept free of OS build tags so the parser and scanner unit tests run on every
// platform; macOS wires bpScanSafari into bpScanProfiles via bp_profiles_darwin.go.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/api"
)

const (
	// safariEpochOffset is seconds between Unix epoch (1970-01-01) and
	// Apple CoreFoundation epoch (2001-01-01T00:00:00Z).
	safariEpochOffset = 978307200.0
	// safariMaxUnixSec is 9999-12-31T23:59:59Z, the upper bound mygo accepts.
	safariMaxUnixSec = 253402300799.0

	safariCookieMinSize = 56
	safariPageHeader    = 0x00000100

	safariFlagSecure   = 0x00000001
	safariFlagHTTPOnly = 0x00000004
	safariFlagSameMask = 0x00000018
	safariFlagSameNone = 0x00000000
	safariFlagSameLax  = 0x00000008
	safariFlagSameStr  = 0x00000018
	safariFlagModern   = 0x00004000
)

// bpSafariCookiePaths lists Safari's Cookies.binarycookies locations under $HOME:
// modern sandboxed Safari first, then the legacy un-sandboxed fallback.
var bpSafariCookiePaths = []string{
	"Library/Containers/com.apple.Safari/Data/Library/Cookies/Cookies.binarycookies",
	"Library/Cookies/Cookies.binarycookies",
}

// bpScanSafari checks Safari's cookie stores under home. On macOS, Safari's
// container is TCC-protected and requires Full Disk Access; permission errors
// surface as bpUnreadable so the UI shows the 1-click Full Disk Access row.
func bpScanSafari(home string, installed func(app string) bool) ([]api.BpProfile, []bpMissing) {
	unreadable := false
	for _, rel := range bpSafariCookiePaths {
		p := filepath.Join(home, filepath.FromSlash(rel))
		f, err := os.Open(p)
		if err == nil {
			st, statErr := f.Stat()
			_ = f.Close()
			if statErr == nil && !st.IsDir() {
				return []api.BpProfile{{
					ID:                   "safari:Default",
					Source:               "safari",
					AppName:              "Safari",
					ProfileName:          "Default",
					ProfileDirectoryName: "Default",
					ProfilePath:          p,
					RootPath:             filepath.Dir(p),
					HasCookies:           true,
				}}, nil
			}
			if errors.Is(statErr, fs.ErrPermission) {
				unreadable = true
			}
			continue
		}
		if errors.Is(err, fs.ErrPermission) {
			log.Printf("browser profiles: Safari: %v", err)
			unreadable = true
		}
	}
	if unreadable {
		return nil, []bpMissing{{AppName: "Safari", Why: bpUnreadable}}
	}
	if installed("Safari") {
		return nil, []bpMissing{{AppName: "Safari", Why: bpNeverOpened}}
	}
	return nil, nil
}

// bpReadProfileCookies dispatches cookie import by browser source.
func bpReadProfileCookies(pr api.BpProfile) ([]mygo.Cookie, error) {
	if pr.Source == "safari" {
		return bpReadSafariCookies(pr)
	}
	return bpReadChromiumCookies(pr)
}

// bpReadSafariCookies reads and parses Safari's Cookies.binarycookies file.
func bpReadSafariCookies(pr api.BpProfile) ([]mygo.Cookie, error) {
	path := pr.ProfilePath
	if path == "" {
		return nil, errors.New("no Safari cookie path specified")
	}
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		path = filepath.Join(path, "Cookies.binarycookies")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return nil, fmt.Errorf("permission denied reading Safari cookies (allow Full Disk Access in System Settings): %w", err)
		}
		return nil, fmt.Errorf("failed to read Safari cookies: %w", err)
	}
	return bpParseSafariCookies(data, time.Now())
}

// bpParseSafariCookies parses Apple's Cookies.binarycookies binary format.
// Expired cookies (expirationDate != 0 and before now) are filtered out;
// session cookies (expirationDate == 0) are preserved with a zero Expires.
func bpParseSafariCookies(data []byte, now time.Time) ([]mygo.Cookie, error) {
	if len(data) < 8 {
		return nil, errors.New("invalid Safari cookies file: truncated header")
	}
	if string(data[0:4]) != "cook" {
		return nil, fmt.Errorf("invalid Safari cookies file: bad magic %q", string(data[0:4]))
	}
	numPages := binary.BigEndian.Uint32(data[4:8])
	headerBytes := uint64(8) + uint64(numPages)*4
	if headerBytes > uint64(len(data)) {
		return nil, errors.New("invalid Safari cookies file: truncated page size table")
	}

	pageSizes := make([]uint32, numPages)
	for i := uint32(0); i < numPages; i++ {
		off := 8 + i*4
		pageSizes[i] = binary.BigEndian.Uint32(data[off : off+4])
	}

	var cookies []mygo.Cookie
	pos := headerBytes
	for pi, rawSize := range pageSizes {
		psz := uint64(rawSize)
		if psz > uint64(len(data))-pos {
			return nil, fmt.Errorf("invalid Safari cookies file: truncated page %d", pi)
		}
		page := data[pos : pos+psz]
		pos += psz

		pageCookies, err := bpParseSafariCookiePage(page, pi, now)
		if err != nil {
			return nil, err
		}
		cookies = append(cookies, pageCookies...)
	}
	return cookies, nil
}

func bpParseSafariCookiePage(page []byte, pageIndex int, now time.Time) ([]mygo.Cookie, error) {
	if len(page) < 8 {
		return nil, fmt.Errorf("invalid Safari cookies page %d: truncated header", pageIndex)
	}
	if hdr := binary.BigEndian.Uint32(page[0:4]); hdr != safariPageHeader {
		return nil, fmt.Errorf("invalid Safari cookies page %d: bad header 0x%08x", pageIndex, hdr)
	}
	numCookies := binary.LittleEndian.Uint32(page[4:8])
	tableEnd := uint64(8) + uint64(numCookies)*4
	if tableEnd > uint64(len(page)) {
		return nil, fmt.Errorf("invalid Safari cookies page %d: truncated cookie offset table", pageIndex)
	}
	if numCookies == 0 {
		return nil, nil
	}

	cookies := make([]mygo.Cookie, 0, numCookies)
	for ci := uint32(0); ci < numCookies; ci++ {
		co := uint64(binary.LittleEndian.Uint32(page[8+ci*4 : 12+ci*4]))
		if co < tableEnd || co > uint64(len(page)) || uint64(len(page))-co < safariCookieMinSize {
			return nil, fmt.Errorf("invalid Safari cookies page %d cookie %d: offset out of bounds", pageIndex, ci)
		}
		csize := uint64(binary.LittleEndian.Uint32(page[co : co+4]))
		if csize < safariCookieMinSize || csize > uint64(len(page))-co {
			return nil, fmt.Errorf("invalid Safari cookies page %d cookie %d: invalid record size %d", pageIndex, ci, csize)
		}
		rec := page[co : co+csize]
		ck, ok, err := bpParseSafariCookieRecord(rec, now)
		if err != nil {
			return nil, fmt.Errorf("invalid Safari cookies page %d cookie %d: %w", pageIndex, ci, err)
		}
		if ok {
			cookies = append(cookies, ck)
		}
	}
	return cookies, nil
}

func bpParseSafariCookieRecord(rec []byte, now time.Time) (mygo.Cookie, bool, error) {
	if len(rec) < safariCookieMinSize {
		return mygo.Cookie{}, false, errors.New("record shorter than header")
	}
	flags := binary.LittleEndian.Uint32(rec[8:12])
	urlOffset := binary.LittleEndian.Uint32(rec[16:20])
	nameOffset := binary.LittleEndian.Uint32(rec[20:24])
	pathOffset := binary.LittleEndian.Uint32(rec[24:28])
	valueOffset := binary.LittleEndian.Uint32(rec[28:32])
	rawExp := math.Float64frombits(binary.LittleEndian.Uint64(rec[40:48]))

	domain, err := bpSafariCString(rec, urlOffset)
	if err != nil {
		return mygo.Cookie{}, false, fmt.Errorf("domain: %w", err)
	}
	name, err := bpSafariCString(rec, nameOffset)
	if err != nil {
		return mygo.Cookie{}, false, fmt.Errorf("name: %w", err)
	}
	path, err := bpSafariCString(rec, pathOffset)
	if err != nil {
		return mygo.Cookie{}, false, fmt.Errorf("path: %w", err)
	}
	value, err := bpSafariCString(rec, valueOffset)
	if err != nil {
		return mygo.Cookie{}, false, fmt.Errorf("value: %w", err)
	}

	if !utf8.ValidString(domain) || !utf8.ValidString(name) || !utf8.ValidString(path) || !utf8.ValidString(value) {
		return mygo.Cookie{}, false, nil
	}
	if domain == "" || name == "" {
		return mygo.Cookie{}, false, nil
	}
	if path == "" {
		path = "/"
	}

	var expires time.Time
	if math.IsNaN(rawExp) || math.IsInf(rawExp, 0) {
		return mygo.Cookie{}, false, nil
	}
	if rawExp != 0 {
		unixSec := math.Floor(rawExp + safariEpochOffset)
		if unixSec <= 0 {
			return mygo.Cookie{}, false, nil
		}
		if unixSec > safariMaxUnixSec {
			unixSec = safariMaxUnixSec
		}
		expires = time.Unix(int64(unixSec), 0).UTC()
		if !now.IsZero() && expires.Before(now) {
			return mygo.Cookie{}, false, nil
		}
	}

	ck := mygo.Cookie{
		Name:     name,
		Value:    value,
		Domain:   domain,
		Path:     path,
		Expires:  expires,
		Secure:   flags&safariFlagSecure != 0,
		HTTPOnly: flags&safariFlagHTTPOnly != 0,
	}
	switch flags & safariFlagSameMask {
	case safariFlagSameLax:
		ck.SameSite = mygo.CookieSameSiteLax
	case safariFlagSameStr:
		ck.SameSite = mygo.CookieSameSiteStrict
	case safariFlagSameNone:
		if ck.Secure && flags&safariFlagModern != 0 {
			ck.SameSite = mygo.CookieSameSiteNone
		}
	}
	return ck, true, nil
}

func bpSafariCString(rec []byte, offset uint32) (string, error) {
	if offset < safariCookieMinSize || uint64(offset) >= uint64(len(rec)) {
		return "", fmt.Errorf("offset %d out of bounds (record size %d)", offset, len(rec))
	}
	end := bytes.IndexByte(rec[offset:], 0)
	if end < 0 {
		return "", fmt.Errorf("unterminated string at offset %d", offset)
	}
	return string(rec[offset : uint64(offset)+uint64(end)]), nil
}
