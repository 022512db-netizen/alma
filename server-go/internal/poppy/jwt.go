package poppy

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
)

var b64 = base64.RawURLEncoding

// publicJWK is the P-256 public key as a JWK (kty, crv, x, y only).
type publicJWK struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func jwkOf(priv *ecdsa.PrivateKey) (publicJWK, error) {
	pub, err := priv.ECDH()
	if err != nil {
		return publicJWK{}, err
	}
	pt := pub.PublicKey().Bytes() // 0x04 || X || Y
	if len(pt) != 65 {
		return publicJWK{}, errors.New("poppy: unexpected P-256 point")
	}
	return publicJWK{Kty: "EC", Crv: "P-256", X: b64.EncodeToString(pt[1:33]), Y: b64.EncodeToString(pt[33:])}, nil
}

// thumbprint is the RFC 7638 JWK thumbprint.
func thumbprint(k publicJWK) string {
	canonical := `{"crv":"` + k.Crv + `","kty":"` + k.Kty + `","x":"` + k.X + `","y":"` + k.Y + `"}`
	sum := sha256.Sum256([]byte(canonical))
	return b64.EncodeToString(sum[:])
}

func newKey() (*ecdsa.PrivateKey, error) {
	return ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
}

// signES256 makes a compact JWS; the signature is JOSE's raw r || s.
func signES256(priv *ecdsa.PrivateKey, header, claims any) (string, error) {
	h, err := json.Marshal(header)
	if err != nil {
		return "", err
	}
	c, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	input := b64.EncodeToString(h) + "." + b64.EncodeToString(c)
	sum := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, priv, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return input + "." + b64.EncodeToString(sig), nil
}

// decodeJWT returns a compact JWT's header and claims, unverified.
func decodeJWT(tok string, header, claims any) error {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return errors.New("poppy: not a compact JWT")
	}
	for i, dst := range []any{header, claims} {
		raw, err := b64.DecodeString(parts[i])
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, dst); err != nil {
			return err
		}
	}
	return nil
}

func randomID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return b64.EncodeToString(b)
}

type sessionHeader struct {
	Typ      string `json:"typ"`
	Alg      string `json:"alg"`
	Kid      string `json:"kid"`
	PoppyDlg string `json:"poppy_dlg"`
}

type sessionClaims struct {
	Iss     string `json:"iss"`
	Aud     string `json:"aud"`
	Sid     string `json:"sid"`
	Sub     string `json:"sub"`
	AgentID string `json:"agent_id,omitempty"`
	Htm     string `json:"htm"`
	Htu     string `json:"htu"`
	Iat     int64  `json:"iat"`
	Jti     string `json:"jti"`
	Ath     string `json:"ath,omitempty"`
}

type delegationHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
	Kid string `json:"kid"`
}

type delegationClaims struct {
	Iss string `json:"iss"`
	Cnf struct {
		JWK map[string]any `json:"jwk"`
	} `json:"cnf"`
	Iat int64  `json:"iat"`
	Exp int64  `json:"exp"`
	Jti string `json:"jti"`
}
