package transfer

import (
	"net"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

// fileURLPath converts a file:// URL to a local path the way Chromium's
// net::FileURLToFilePath does, which is what an Electron drop yields.
// On POSIX a host is accepted only when it is obviously local (localhost,
// *.localhost, a loopback address); on Windows any other host is a UNC
// share. A percent-encoded separator or NUL fails the whole URL.
func fileURLPath(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "file") || u.Opaque != "" || u.Port() != "" {
		return "", false
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") || strings.EqualFold(host, "localhost.") {
		host = ""
	}
	windows := runtime.GOOS == "windows"
	if host != "" && !windows && !isLocalhost(host) {
		return "", false
	}
	enc := strings.ToLower(u.EscapedPath())
	if strings.Contains(enc, "%2f") || strings.Contains(enc, "%00") || strings.ContainsRune(u.Path, 0) ||
		(windows && strings.Contains(enc, "%5c")) {
		return "", false
	}
	p := u.Path
	if p == "" {
		return "", false
	}
	if windows {
		if host != "" {
			p = `\\` + host + p
		} else {
			p = strings.TrimLeft(p, `/\`)
		}
		p = strings.ReplaceAll(p, "/", `\`)
	}
	p = filepath.FromSlash(p)
	if !filepath.IsAbs(p) {
		return "", false
	}
	return p, true
}

// isLocalhost mirrors net::HostStringIsLocalhost.
func isLocalhost(host string) bool {
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		return ip.IsLoopback()
	}
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	return h == "localhost" || strings.HasSuffix(h, ".localhost")
}
