// Package authbase is the test override for the account services' network
// endpoints (B16): with ALMA_TEST_AUTH_BASE set (contract.sh sets it for
// both servers), a request to https://<host><path> goes to
// <base>/<host><path> instead, so the suite's in-process mock answers
// Anthropic's OAuth/API hosts and GitHub's, and no test reaches a real
// service. Mirrored by electron/auth-endpoint.ts.
package authbase

import (
	"os"
	"strings"
)

// Env is the variable both servers read.
const Env = "ALMA_TEST_AUTH_BASE"

// URL rewrites an https endpoint for the test mock; unchanged otherwise.
func URL(raw string) string {
	base := strings.TrimRight(os.Getenv(Env), "/")
	if base == "" || !strings.HasPrefix(raw, "https://") {
		return raw
	}
	return base + "/" + strings.TrimPrefix(raw, "https://")
}

// Testing reports whether the override is on. The services then never
// read the macOS keychain, so a test cannot pick up a real credential.
func Testing() bool { return os.Getenv(Env) != "" }
