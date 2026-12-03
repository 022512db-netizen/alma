package webhooks

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"hash"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Verify kinds: how a sender proves a delivery is theirs.
const (
	VerifyHMAC     = "hmac"     // X-Alma-Signature (or X-Hub-Signature-256, X-Signature-256): sha256=<hex HMAC of the body>
	VerifyGitHub   = "github"   // X-Hub-Signature-256
	VerifyStripe   = "stripe"   // Stripe-Signature: t=…,v1=…
	VerifySlack    = "slack"    // X-Slack-Signature + X-Slack-Request-Timestamp
	VerifyStandard = "standard" // Standard Webhooks / Svix: webhook-id, webhook-timestamp, webhook-signature
	VerifyToken    = "token"    // the secret itself: Authorization: Bearer, X-Alma-Token, X-Gitlab-Token or ?token=
)

// Kinds lists the verify kinds, the default first.
var Kinds = []string{VerifyHMAC, VerifyGitHub, VerifyStripe, VerifySlack, VerifyStandard, VerifyToken}

func validKind(k string) bool {
	for _, x := range Kinds {
		if x == k {
			return true
		}
	}
	return false
}

// Tolerance is how far a signed timestamp may be from now (Stripe's,
// Slack's and Standard Webhooks' own default): an old delivery replayed
// later is refused.
const Tolerance = 5 * time.Minute

var (
	errNoSignature  = errors.New("missing signature")
	errBadSignature = errors.New("signature does not match")
	errStale        = errors.New("timestamp outside the 5-minute window")
)

func mac(h func() hash.Hash, key []byte, parts ...string) []byte {
	m := hmac.New(h, key)
	for _, p := range parts {
		m.Write([]byte(p))
	}
	return m.Sum(nil)
}

// sameSig compares a hex (or base64) signature with sum in constant time.
func sameSig(sig string, sum []byte) bool {
	sig = strings.TrimSpace(sig)
	if b, err := hex.DecodeString(sig); err == nil && len(b) == len(sum) {
		return hmac.Equal(b, sum)
	}
	if b, err := base64.StdEncoding.DecodeString(sig); err == nil && len(b) == len(sum) {
		return hmac.Equal(b, sum)
	}
	return false
}

func fresh(ts string, now time.Time) error {
	n, err := strconv.ParseInt(strings.TrimSpace(ts), 10, 64)
	if err != nil {
		return errNoSignature
	}
	d := now.Sub(time.Unix(n, 0))
	if d < -Tolerance || d > Tolerance {
		return errStale
	}
	return nil
}

// Verify checks a delivery against the trigger's secret.
func Verify(kind, secret string, h http.Header, q url.Values, body []byte, now time.Time) error {
	if secret == "" {
		return errors.New("trigger has no secret")
	}
	key := []byte(secret)
	switch kind {
	case VerifyGitHub, VerifyHMAC, "":
		names := []string{"X-Hub-Signature-256"}
		if kind != VerifyGitHub {
			names = []string{"X-Alma-Signature", "X-Hub-Signature-256", "X-Signature-256", "X-Signature"}
		}
		for _, n := range names {
			v := h.Get(n)
			if v == "" {
				continue
			}
			if rest, ok := strings.CutPrefix(v, "sha1="); ok && kind != VerifyGitHub {
				if sameSig(rest, mac(sha1.New, key, string(body))) {
					return nil
				}
				return errBadSignature
			}
			v = strings.TrimPrefix(v, "sha256=")
			if sameSig(v, mac(sha256.New, key, string(body))) {
				return nil
			}
			return errBadSignature
		}
		return errNoSignature
	case VerifyStripe:
		v := h.Get("Stripe-Signature")
		if v == "" {
			return errNoSignature
		}
		var ts string
		var sigs []string
		for _, f := range strings.Split(v, ",") {
			k, val, _ := strings.Cut(strings.TrimSpace(f), "=")
			switch k {
			case "t":
				ts = val
			case "v1":
				sigs = append(sigs, val)
			}
		}
		if ts == "" || len(sigs) == 0 {
			return errNoSignature
		}
		sum := mac(sha256.New, key, ts, ".", string(body))
		for _, s := range sigs {
			if sameSig(s, sum) {
				return fresh(ts, now)
			}
		}
		return errBadSignature
	case VerifySlack:
		ts, sig := h.Get("X-Slack-Request-Timestamp"), h.Get("X-Slack-Signature")
		if ts == "" || sig == "" {
			return errNoSignature
		}
		if !sameSig(strings.TrimPrefix(sig, "v0="), mac(sha256.New, key, "v0:", ts, ":", string(body))) {
			return errBadSignature
		}
		return fresh(ts, now)
	case VerifyStandard:
		get := func(n string) string {
			if v := h.Get("Webhook-" + n); v != "" {
				return v
			}
			return h.Get("Svix-" + n)
		}
		id, ts, sig := get("Id"), get("Timestamp"), get("Signature")
		if id == "" || ts == "" || sig == "" {
			return errNoSignature
		}
		k := key
		if b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_")); err == nil && strings.HasPrefix(secret, "whsec_") {
			k = b
		}
		sum := mac(sha256.New, k, id, ".", ts, ".", string(body))
		for _, s := range strings.Fields(sig) {
			if v, ok := strings.CutPrefix(s, "v1,"); ok && sameSig(v, sum) {
				return fresh(ts, now)
			}
		}
		return errBadSignature
	case VerifyToken:
		got := ""
		if a := h.Get("Authorization"); a != "" {
			got = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(a, "Bearer "), "bearer "))
		}
		for _, n := range []string{"X-Alma-Token", "X-Gitlab-Token", "X-Webhook-Token"} {
			if got == "" {
				got = h.Get(n)
			}
		}
		if got == "" {
			got = q.Get("token")
		}
		if got == "" {
			return errNoSignature
		}
		if subtle.ConstantTimeCompare([]byte(got), key) == 1 {
			return nil
		}
		return errBadSignature
	}
	return errors.New("unknown verify kind " + kind)
}

// Sign is what a sender of the default kind puts in X-Alma-Signature.
func Sign(secret string, body []byte) string {
	return "sha256=" + hex.EncodeToString(mac(sha256.New, []byte(secret), string(body)))
}
