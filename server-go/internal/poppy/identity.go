package poppy

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Identity: User IDs (5.1), Sessions (5.2, 5.5) and delegated keys.
//
// User IDs are random, one per Company identifier, kept in
// {DataDir}/poppy/state.json (0600) and never derived from anything about
// the user. Delegated keys are generated here and live only in memory, one
// per User ID; Alma's identity service signs a delegation for each
// (poppy-identity/). Its private key never reaches this machine.

const renewBefore = time.Hour

type stateFile struct {
	Users map[string]string `json:"users"` // Company identifier -> User ID
}

type delegated struct {
	priv *ecdsa.PrivateKey
	kid  string
	dlg  string
	exp  time.Time
}

func (s *Service) statePath() string {
	return filepath.Join(s.DataDir, "poppy", "state.json")
}

// loadState reads the state file once; callers hold s.mu.
func (s *Service) loadState() error {
	if s.state != nil {
		return nil
	}
	st := &stateFile{Users: map[string]string{}}
	b, err := os.ReadFile(s.statePath())
	switch {
	case err == nil:
		if err := json.Unmarshal(b, st); err != nil {
			return fmt.Errorf("poppy: %s is corrupt: %w", s.statePath(), err)
		}
		if st.Users == nil {
			st.Users = map[string]string{}
		}
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	s.state = st
	return nil
}

func (s *Service) saveState() error {
	if err := os.MkdirAll(filepath.Dir(s.statePath()), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.statePath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.statePath())
}

// userID returns this user's ID at the Company, creating it once.
func (s *Service) userID(identifier string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadState(); err != nil {
		return "", err
	}
	if id := s.state.Users[identifier]; id != "" {
		return id, nil
	}
	id := randomID()
	s.state.Users[identifier] = id
	if err := s.saveState(); err != nil {
		delete(s.state.Users, identifier)
		return "", err
	}
	return id, nil
}

type session struct {
	sid     string
	version string
	ext     string
}

func sessionKey(identifier, thread string) string {
	if thread == "" {
		thread = "-"
	}
	return identifier + "\x00" + thread
}

// session is the thread's Session with the Company. A new one starts when
// asked (session_ended), or when the version or extensions changed, which
// a Session can't (3.4).
func (s *Service) session(c *Company, thread string, renew bool) session {
	key := sessionKey(c.Identifier, thread)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessions == nil {
		s.sessions = map[string]session{}
	}
	cur, ok := s.sessions[key]
	if ok && !renew && cur.version == c.Version && cur.ext == c.Extensions {
		return cur
	}
	cur = session{sid: randomID(), version: c.Version, ext: c.Extensions}
	s.sessions[key] = cur
	return cur
}

// delegatedKey returns the User ID's delegated key, getting a new one
// before the delegation runs out.
func (s *Service) delegatedKey(ctx context.Context, userID string) (*delegated, error) {
	s.mu.Lock()
	k := s.keys[userID]
	s.mu.Unlock()
	if k != nil && k.exp.Sub(s.now()) > renewBefore {
		return k, nil
	}
	priv, err := newKey()
	if err != nil {
		return nil, err
	}
	jwk, err := jwkOf(priv)
	if err != nil {
		return nil, err
	}
	dlg, exp, err := s.requestDelegation(ctx, jwk)
	if err != nil {
		if k != nil && k.exp.After(s.now().Add(time.Minute)) {
			return k, nil // keep using the old one while it lasts
		}
		return nil, err
	}
	k = &delegated{priv: priv, kid: thumbprint(jwk), dlg: dlg, exp: exp}
	s.mu.Lock()
	if s.keys == nil {
		s.keys = map[string]*delegated{}
	}
	s.keys[userID] = k
	s.mu.Unlock()
	return k, nil
}

// requestDelegation asks Alma's identity service to vouch for jwk. The
// request names no user and no Company.
func (s *Service) requestDelegation(ctx context.Context, jwk publicJWK) (string, time.Time, error) {
	body, _ := json.Marshal(map[string]any{"jwk": jwk})
	ctx, cancel := context.WithTimeout(ctx, docTimeout)
	defer cancel()
	endpoint := s.signerURL() + "/delegations"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", time.Time{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.client(false).Do(req)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("poppy: getting a delegation from %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, docLimit))
	if err != nil {
		return "", time.Time{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return "", time.Time{}, fmt.Errorf("poppy: %s answered HTTP %d: %s", endpoint, resp.StatusCode, bytes.TrimSpace(raw))
	}
	var out struct {
		Delegation string `json:"delegation"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.Delegation == "" {
		return "", time.Time{}, fmt.Errorf("poppy: %s returned no delegation", endpoint)
	}
	// Check it says what a Company will check (5.2), so a broken signer
	// fails here rather than as invalid_session everywhere.
	var h delegationHeader
	var c delegationClaims
	if err := decodeJWT(out.Delegation, &h, &c); err != nil {
		return "", time.Time{}, fmt.Errorf("poppy: the delegation is malformed: %w", err)
	}
	got, _ := c.Cnf.JWK["x"].(string)
	gotY, _ := c.Cnf.JWK["y"].(string)
	now := s.now().Unix()
	switch {
	case h.Typ != "poppy-delegation+jwt" || (h.Alg != "ES256" && h.Alg != "PS384"):
		return "", time.Time{}, errors.New("poppy: the delegation has the wrong typ or alg")
	case c.Iss != s.ClientID():
		return "", time.Time{}, fmt.Errorf("poppy: the delegation is for %q, not %q", c.Iss, s.ClientID())
	case got != jwk.X || gotY != jwk.Y || len(c.Cnf.JWK) != 4:
		return "", time.Time{}, errors.New("poppy: the delegation names another key")
	case c.Exp <= now || c.Exp-c.Iat > 24*3600:
		return "", time.Time{}, errors.New("poppy: the delegation is expired or too long")
	}
	return out.Delegation, time.Unix(c.Exp, 0), nil
}

// sessionJWT signs the Session header for one request (5.2).
func (s *Service) sessionJWT(ctx context.Context, c *Company, sess session, method string, u string) (string, error) {
	userID, err := s.userID(c.Identifier)
	if err != nil {
		return "", err
	}
	k, err := s.delegatedKey(ctx, userID)
	if err != nil {
		return "", err
	}
	if !s.now().Before(k.exp) {
		return "", errors.New("poppy: the delegation has expired")
	}
	return signES256(k.priv,
		sessionHeader{Typ: "poppy-session+jwt", Alg: "ES256", Kid: k.kid, PoppyDlg: k.dlg},
		sessionClaims{
			Iss: s.ClientID(),
			Aud: c.Identifier,
			Sid: sess.sid,
			Sub: userID,
			Htm: method,
			Htu: u,
			Iat: s.now().Unix(),
			Jti: randomID(),
		})
}
