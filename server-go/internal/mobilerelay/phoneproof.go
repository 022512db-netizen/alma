package mobilerelay

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
)

// PhoneProofHeader marks a request a paired phone's tunnel carried to the
// local server. Its value is a secret of this process, so only the tunnels
// can set it: a local script that POSTs to 127.0.0.1 cannot. Routes that
// treat a phone's tap as the user's own (updatehost's install) check it
// with FromPhone. The team host's tunnels never set it.
const PhoneProofHeader = "X-Alma-Phone-Proof"

var phoneProof = func() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "" // FromPhone never matches an empty proof
	}
	return hex.EncodeToString(b)
}()

// markPhone sets the proof on a tunneled request's headers, over whatever
// the far end sent under that name.
func markPhone(h http.Header, phone bool) {
	h.Del(PhoneProofHeader)
	if phone && phoneProof != "" {
		h.Set(PhoneProofHeader, phoneProof)
	}
}

// FromPhone reports whether r came through a paired phone's tunnel: it
// carries this process's proof, or extra (the bridge secret Node's
// LAN-direct responder sends, when set).
func FromPhone(r *http.Request, extra string) bool {
	v := r.Header.Get(PhoneProofHeader)
	if v == "" {
		return false
	}
	for _, want := range []string{phoneProof, extra} {
		if want != "" && subtle.ConstantTimeCompare([]byte(v), []byte(want)) == 1 {
			return true
		}
	}
	return false
}
