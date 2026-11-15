package poppy

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Operator signatures (spec 5.3; Poppy UCP extension 4; UCP "Signatures").
//
// Every request that carries the Session header also carries an HTTP
// Message Signature (RFC 9421) in Web Bot Auth's shape, by Alma's operator
// key, so a Company's edge can tell Alma's traffic from other bots before
// the request reaches its application. One signature serves Poppy and UCP:
// it covers poppy-session and authorization (Poppy), and the target, body,
// ucp-agent, signature-agent and idempotency-key (UCP).
//
// The operator key lives in Alma's identity service (poppy-identity), never
// here. This builds the signature base and sends only its SHA-256 to the
// service's /sign, so the service never sees the Company or the request.
//
// It's a SHOULD: when the service can't sign, the request goes out without
// a signature, and Alma stops asking for a minute.

const (
	sigLifetime  = 5 * time.Minute
	sigTimeout   = 3 * time.Second
	sigBackoff   = time.Minute
	sigKidMaxAge = time.Hour
	sigLabel     = "sig1"
)

// sigHeaders are the headers the signature adds; nothing else may set them.
var sigHeaders = []string{"Signature", "Signature-Input", "Signature-Agent", "Content-Digest"}

// signOperator signs req, whose body is body, as the last step before it's
// sent: after the body, UCP-Agent and the Session JWT (guides, "Operator
// signatures"). profile is the UCP platform profile the request names, or "".
func (s *Service) signOperator(ctx context.Context, req *http.Request, body []byte, profile string) {
	for _, h := range sigHeaders {
		req.Header.Del(h)
	}
	if err := s.trySign(ctx, req, body, profile); err != nil {
		log.Printf("[poppy] %s: no operator signature: %v", req.URL.Host, err)
	}
}

func (s *Service) trySign(ctx context.Context, req *http.Request, body []byte, profile string) error {
	s.mu.Lock()
	failed := s.sigFailed
	kid := s.opKid
	if s.now().Sub(s.opKidAt) > sigKidMaxAge {
		kid = ""
	}
	s.mu.Unlock()
	if !failed.IsZero() && s.now().Sub(failed) < sigBackoff {
		return errors.New("the signing service failed recently")
	}
	outer := ctx
	ctx, cancel := context.WithTimeout(ctx, sigTimeout)
	defer cancel()
	err := func() error {
		if kid == "" {
			k, err := s.operatorKid(ctx)
			if err != nil {
				return err
			}
			kid = k
		}
		// Content-Digest (RFC 9530) over the bytes as sent.
		h := http.Header{}
		if len(body) > 0 {
			sum := sha256.Sum256(body)
			h.Set("Content-Digest", "sha-256=:"+base64.StdEncoding.EncodeToString(sum[:])+":")
		}
		// Signature-Agent says where the key is: the UCP profile itself
		// (its keys) for a UCP request, else the Web Bot Auth directory at
		// the identity service's origin.
		if profile != "" {
			h.Set("Signature-Agent", sigLabel+"="+sfString(profile)+";type=jwks_uri")
		} else {
			h.Set("Signature-Agent", sigLabel+"="+sfString(s.signerURL()))
		}
		for k, v := range h {
			req.Header[k] = v
		}
		created := s.now().Unix()
		nonce := make([]byte, 64)
		if _, err := rand.Read(nonce); err != nil {
			return err
		}
		for try := 0; ; try++ {
			params := sigParams(req, len(body) > 0, kid, created, b64.EncodeToString(nonce))
			base, err := signatureBase(req, params)
			if err != nil {
				return err
			}
			sum := sha256.Sum256([]byte(base))
			sig, got, err := s.requestSignature(ctx, sum[:])
			if err != nil {
				return err
			}
			if got != kid {
				// The key was rotated: sign again with the new keyid,
				// which is part of what's signed.
				s.mu.Lock()
				s.opKid, s.opKidAt = got, s.now()
				s.mu.Unlock()
				if try == 0 && got != "" {
					kid = got
					continue
				}
				return fmt.Errorf("the signing service answered with key %q, not %q", got, kid)
			}
			req.Header.Set("Signature-Input", sigLabel+"="+params)
			req.Header.Set("Signature", sigLabel+"=:"+base64.StdEncoding.EncodeToString(sig)+":")
			return nil
		}
	}()
	s.mu.Lock()
	switch {
	case err == nil:
		s.sigFailed = time.Time{}
	case outer.Err() == nil: // the service failed, not the caller
		s.sigFailed = s.now()
	}
	s.mu.Unlock()
	if err != nil {
		for _, h := range sigHeaders {
			req.Header.Del(h)
		}
	}
	return err
}

// sigParams is the Signature-Input member value: the covered components
// and the parameters. UCP's closed set, plus Poppy's poppy-session and
// authorization; each header only when the request has it.
func sigParams(req *http.Request, hasBody bool, kid string, created int64, nonce string) string {
	comps := []string{`"@method"`, `"@authority"`, `"@path"`}
	if req.URL.RawQuery != "" {
		comps = append(comps, `"@query"`)
	}
	for _, h := range []string{"poppy-session", "authorization", "ucp-agent"} {
		if req.Header.Get(h) != "" {
			comps = append(comps, strconv.Quote(h))
		}
	}
	comps = append(comps, `"signature-agent";key="`+sigLabel+`"`)
	if req.Header.Get("Idempotency-Key") != "" {
		comps = append(comps, `"idempotency-key"`)
	}
	if hasBody {
		comps = append(comps, `"content-digest"`)
		if req.Header.Get("Content-Type") != "" {
			comps = append(comps, `"content-type"`)
		}
	}
	return "(" + strings.Join(comps, " ") + ")" +
		";created=" + strconv.FormatInt(created, 10) +
		";expires=" + strconv.FormatInt(created+int64(sigLifetime/time.Second), 10) +
		";keyid=" + sfString(kid) +
		";nonce=" + sfString(nonce) +
		`;tag="web-bot-auth"`
}

// signatureBase is RFC 9421 §2.5's signature base for the components params
// lists, as req will be sent.
func signatureBase(req *http.Request, params string) (string, error) {
	end := strings.IndexByte(params, ')')
	if !strings.HasPrefix(params, "(") || end < 0 {
		return "", errors.New("bad signature params")
	}
	var b strings.Builder
	for _, comp := range strings.Fields(params[1:end]) {
		name, key, _ := strings.Cut(comp, ";")
		name = strings.Trim(name, `"`)
		var v string
		switch name {
		case "@method":
			v = strings.ToUpper(req.Method)
		case "@authority":
			v = authority(req)
		case "@path":
			v = req.URL.EscapedPath()
			if v == "" {
				v = "/"
			}
		case "@query":
			v = "?" + req.URL.RawQuery
		case "signature-agent":
			// ;key="sig1": the dictionary member's value (RFC 9421 2.1.2).
			want := strings.TrimSuffix(strings.TrimPrefix(key, `key="`), `"`)
			member, ok := strings.CutPrefix(req.Header.Get("Signature-Agent"), want+"=")
			if !ok {
				return "", errors.New("Signature-Agent has no member " + want)
			}
			v = member
		default:
			vals := req.Header.Values(name)
			if len(vals) == 0 {
				return "", errors.New("no " + name + " header to cover")
			}
			for i := range vals {
				vals[i] = strings.TrimSpace(vals[i])
			}
			v = strings.Join(vals, ", ")
		}
		b.WriteString(comp + ": " + v + "\n")
	}
	b.WriteString(`"@signature-params": ` + params)
	return b.String(), nil
}

// authority is the host the request goes to, lowercased, without the
// default port (RFC 9421 2.2.3).
func authority(req *http.Request) string {
	h := req.Host
	if h == "" {
		h = req.URL.Host
	}
	return strings.TrimSuffix(strings.ToLower(h), ":443")
}

// sfString is an RFC 8941 sf-string.
func sfString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// operatorKid is the operator key's id, from the identity service's Web
// Bot Auth directory.
func (s *Service) operatorKid(ctx context.Context) (string, error) {
	endpoint := s.signerURL() + "/.well-known/http-message-signatures-directory"
	raw, err := s.signerCall(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	var dir struct {
		Keys []struct {
			Kid string `json:"kid"`
		} `json:"keys"`
	}
	if json.Unmarshal(raw, &dir) != nil || len(dir.Keys) == 0 || dir.Keys[0].Kid == "" {
		return "", fmt.Errorf("%s lists no key", endpoint)
	}
	s.mu.Lock()
	s.opKid, s.opKidAt = dir.Keys[0].Kid, s.now()
	s.mu.Unlock()
	return dir.Keys[0].Kid, nil
}

// requestSignature has the identity service sign digest, SHA-256 of the
// signature base, and returns the raw r||s signature and the key's id.
func (s *Service) requestSignature(ctx context.Context, digest []byte) ([]byte, string, error) {
	body, _ := json.Marshal(map[string]string{"digest": b64.EncodeToString(digest)})
	raw, err := s.signerCall(ctx, http.MethodPost, s.signerURL()+"/sign", body)
	if err != nil {
		return nil, "", err
	}
	var out struct {
		Signature string `json:"signature"`
		Keyid     string `json:"keyid"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, "", err
	}
	sig, err := b64.DecodeString(out.Signature)
	if err != nil || len(sig) != 64 {
		return nil, "", errors.New("the signing service returned no ES256 signature")
	}
	return sig, out.Keyid, nil
}

func (s *Service) signerCall(ctx context.Context, method, endpoint string, body []byte) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.client(false).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, docLimit))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered HTTP %d", endpoint, resp.StatusCode)
	}
	return raw, nil
}
