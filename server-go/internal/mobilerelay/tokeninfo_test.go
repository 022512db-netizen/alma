package mobilerelay

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func fakeRelayToken(payload string) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"HS256","typ":"JWT"}`)) + "." + enc([]byte(payload)) + ".sig"
}

func TestTokenRejectionNamesAnExpiredToken(t *testing.T) {
	now := time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)
	expired := fakeRelayToken(`{"sub":"u1","aud":"alma-relay","exp":1796195340}`) // 2026-12-02 07:09 UTC
	fresh := fakeRelayToken(`{"sub":"u1","aud":"alma-relay","exp":1801379340}`)
	said := "Sign in with your Alma account to use this relay"

	got := tokenRejection(expired, said, now)
	if !strings.Contains(got, "expired on 2026-12-02 07:09 UTC") || !strings.Contains(got, "Settings → Remote Access") {
		t.Fatalf("expired: %q", got)
	}
	if got := tokenRejection(fresh, said, now); got != said {
		t.Fatalf("fresh: %q", got)
	}
	if got := tokenRejection("", said, now); got != said {
		t.Fatalf("none: %q", got)
	}
	if got := tokenRejection("not-a-jwt", said, now); got != said {
		t.Fatalf("garbage: %q", got)
	}

	for key, want := range map[string]string{
		"":          "no Alma account token",
		expired:     "expired 2026-12-02 07:09 UTC",
		fresh:       "valid until 2027-01-31",
		"not-a-jwt": "without an expiry (9 characters)",
	} {
		if got := describeRelayToken(key, now); !strings.Contains(got, want) {
			t.Errorf("describe(%q) = %q, want %q", key, got, want)
		}
		if key != "" && strings.Contains(describeRelayToken(key, now), key) {
			t.Errorf("the token itself is in the log line")
		}
	}
}
