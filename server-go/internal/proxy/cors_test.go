package proxy

import (
	"net/http"
	"testing"
)

// TestOneCORSHeader: Node names an allowed page too, and two headers are
// none to a browser. The caller (originguard) sets the one that counts.
func TestOneCORSHeader(t *testing.T) {
	_, front := newPair(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "https://tools.example")
	}))
	res, err := http.Get(front.URL + "/x")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if v := res.Header.Values("Access-Control-Allow-Origin"); len(v) != 0 {
		t.Fatal(v)
	}
}
