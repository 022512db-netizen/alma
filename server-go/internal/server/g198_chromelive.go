package server

import (
	"net/http"
	"net/url"
	"os"

	"github.com/yetone/alma/server-go/internal/chromelive"
	"github.com/yetone/alma/server-go/internal/terminal"
)

// G198: the Remote Browser (/ws/chrome) on Go, beside the Chrome Relay's
// socket it drives (B37). In Node it mirrored a socket Go owns and never
// heard the extension's CDP events: no screencast frames, only a still
// picture, and page changes only by the poll. ALMA_NODE_CHROME_LIVE=1
// leaves it to Node.

func (s *Server) startChromeLive() {
	if s.Chrome == nil || os.Getenv("ALMA_NODE_CHROME_LIVE") == "1" {
		return
	}
	s.ChromeLive = &chromelive.Service{Relay: s.Chrome}
	// A paired phone removed: its Remote Browser closes too.
	s.Chrome.OnClosePhones(s.ChromeLive.ClosePhones)
}

// chromeLiveSocket serves /ws/chrome (Node matched it on the pathname).
func (s *Server) chromeLiveSocket(w http.ResponseWriter, r *http.Request) bool {
	if s.ChromeLive == nil || terminal.Pathname(r.RequestURI) != chromelive.Path {
		return false
	}
	q, err := url.ParseQuery(rawQuery(r.RequestURI))
	if err != nil {
		return false // a query Go reads otherwise than URLSearchParams: Node's
	}
	phone := isPhoneRequest(r.Header)
	if phone && s.Bridge != nil {
		s.Bridge.PhoneSeen()
	}
	s.ChromeLive.ServeHTTP(w, r, q, s.revoked(r.Context(), r.Header), phone)
	return true
}
