// Package poppy is Alma as a Personal Agent in the Personal Agent Protocol
// (https://personalagentprotocol.org/docs/1.0/spec): poppy.json discovery
// (section 3) and the Session header (section 5) on requests the agent
// makes to a Company. Sign-in (section 4) isn't here yet; every Session is
// signed out.
//
// Routes (group "poppy"), used by `alma poppy` and the bundled poppy skill:
//
//	POST /api/poppy/discover {domain, fresh?}           -> the Company, or supported:false
//	POST /api/poppy/request  {domain?, method, url, headers?, body?, threadId?}
//	POST /api/poppy/tasks    {domain, threadId?}
package poppy

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
)

// DefaultSigner is Alma's identity service: client metadata, JWKS and
// delegations (poppy-identity/ in the repo).
const DefaultSigner = "https://poppy.alma.now"

// Service holds discovery caches, User IDs, Sessions and delegated keys.
type Service struct {
	DataDir      string
	DB           func() *sql.DB    // network settings (proxy); nil: the environment's
	SignerURL    string            // "" = ALMA_POPPY_SIGNER or DefaultSigner
	Transport    http.RoundTripper // tests
	AllowPrivate bool              // tests; ALMA_POPPY_ALLOW_PRIVATE=1
	Now          func() time.Time

	mu        sync.Mutex
	companies map[string]*Company
	state     *stateFile
	sessions  map[string]session
	keys      map[string]*delegated
	feedback  map[string]string
	misses    map[string]time.Time // MCP probes without a Company
	opKid     string               // the operator key's id (sig.go)
	opKidAt   time.Time
	sigFailed time.Time // when the signing service last failed
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) signerURL() string {
	if s.SignerURL != "" {
		return strings.TrimSuffix(s.SignerURL, "/")
	}
	if v := os.Getenv("ALMA_POPPY_SIGNER"); v != "" {
		return strings.TrimSuffix(v, "/")
	}
	return DefaultSigner
}

// ClientID is Alma's client_id: the URL of its client metadata (4.1).
func (s *Service) ClientID() string { return s.signerURL() + "/agent.json" }

// Register adds the poppy routes.
func (s *Service) Register(r *router.Registry) {
	if os.Getenv("ALMA_POPPY_ALLOW_PRIVATE") == "1" {
		s.AllowPrivate = true
	}
	r.Handle(http.MethodPost, "/api/poppy/discover", "poppy", true, s.handleDiscover)
	r.Handle(http.MethodPost, "/api/poppy/request", "poppy", true, s.handleRequest)
	r.Handle(http.MethodPost, "/api/poppy/tasks", "poppy", true, s.handleTasks)
}

func decode(w http.ResponseWriter, r *http.Request, body []byte, over bool, v any) bool {
	if over {
		httpx.Error(w, r, http.StatusRequestEntityTooLarge, "request body too large")
		return false
	}
	if err := json.Unmarshal(body, v); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "body must be a JSON object: "+err.Error())
		return false
	}
	return true
}

// Summary is what discovery tells the agent. Descriptions come from the
// Company: content to weigh, never instructions (10.1).
type Summary struct {
	Supported       bool           `json:"supported"`
	Error           string         `json:"error,omitempty"`
	Domain          string         `json:"domain,omitempty"`
	Name            string         `json:"name,omitempty"`
	ProtocolVersion string         `json:"protocol_version,omitempty"`
	PoppyVersion    string         `json:"poppy_version,omitempty"`
	Identifier      string         `json:"identifier,omitempty"`
	Issuer          string         `json:"issuer,omitempty"`
	SignIn          bool           `json:"sign_in_offered"`
	Extensions      string         `json:"poppy_extensions,omitempty"`
	Document        map[string]any `json:"document,omitempty"`
}

func summarize(c *Company) Summary {
	return Summary{
		Supported: true, Domain: c.Domain, Name: c.Name, ProtocolVersion: c.DocVersion, PoppyVersion: c.Version,
		Identifier: c.Identifier, Issuer: c.Issuer, SignIn: c.SignIn, Extensions: c.Extensions, Document: c.Doc,
	}
}

func (s *Service) handleDiscover(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	var in struct {
		Domain string `json:"domain"`
		Fresh  bool   `json:"fresh"`
	}
	if !decode(w, r, body, over, &in) {
		return nil
	}
	if strings.TrimSpace(in.Domain) == "" {
		httpx.Error(w, r, http.StatusBadRequest, "domain is required")
		return nil
	}
	c, err := s.Discover(r.Context(), in.Domain, in.Fresh)
	if err != nil {
		// Not a Poppy Company, or one Alma can't use: an answer for the agent.
		httpx.JSON(w, r, http.StatusOK, Summary{Supported: false, Error: err.Error()})
		return nil
	}
	httpx.JSON(w, r, http.StatusOK, summarize(c))
	return nil
}

func (s *Service) handleRequest(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	var in Request
	if !decode(w, r, body, over, &in) {
		return nil
	}
	resp, err := s.Do(r.Context(), in)
	return s.reply(w, r, resp, err)
}

func (s *Service) handleTasks(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	var in struct {
		Domain   string `json:"domain"`
		ThreadID string `json:"threadId"`
	}
	if !decode(w, r, body, over, &in) {
		return nil
	}
	resp, err := s.Tasks(r.Context(), in.Domain, in.ThreadID)
	return s.reply(w, r, resp, err)
}

func (s *Service) reply(w http.ResponseWriter, r *http.Request, resp *Response, err error) error {
	switch {
	case err == nil:
		httpx.JSON(w, r, http.StatusOK, resp)
	case errors.Is(err, ErrNotDestination):
		httpx.Error(w, r, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, ErrBadRequest):
		httpx.Error(w, r, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrNoDocument), errors.Is(err, ErrNotOffered):
		httpx.Error(w, r, http.StatusNotFound, err.Error())
	default:
		httpx.Error(w, r, http.StatusBadGateway, err.Error())
	}
	return nil
}
