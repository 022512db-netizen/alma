package mobilerelay

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPhoneProof(t *testing.T) {
	h := http.Header{}
	h.Set(PhoneProofHeader, "forged")
	markPhone(h, false)
	if h.Get(PhoneProofHeader) != "" {
		t.Fatal("an unmarked tunnel kept the far end's header")
	}
	markPhone(h, true)
	r := httptest.NewRequest("POST", "/api/update/install", nil)
	r.Header = h
	if !FromPhone(r, "") {
		t.Fatal("a phone tunnel's request is not from a phone")
	}
	r.Header = http.Header{}
	r.Header.Set(PhoneProofHeader, "bridge-secret")
	if FromPhone(r, "") || !FromPhone(r, "bridge-secret") {
		t.Fatal("the bridge secret is the only other proof")
	}
	r.Header.Set(PhoneProofHeader, "nope")
	if FromPhone(r, "bridge-secret") {
		t.Fatal("a wrong proof passed")
	}
	r.Header.Del(PhoneProofHeader)
	if FromPhone(r, "") {
		t.Fatal("no header passed with an empty extra")
	}
}
