package server

// G183: Go serves GET /api/tts/speech/events (tts/events.go) and relays the
// speech runtime's events from Node's own route while Node is up.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// ttsEventsClient has no timeout: the stream is open for as long as Node
// and a subscriber are.
var ttsEventsClient = &http.Client{}

// ttsNodeEvents is tts.Service.NodeEvents: Node's stream, once a Node child
// is ready (waiting does not wake it).
func (s *Server) ttsNodeEvents(ctx context.Context) (io.ReadCloser, error) {
	if s.Child == nil {
		return nil, errors.New("no Node child")
	}
	if err := s.Child.WaitReady(ctx); err != nil {
		return nil, err
	}
	addr := s.Child.Addr()
	if addr == "" {
		return nil, errors.New("Node has no address")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/api/tts/speech/events", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set(nodebridge.SecretHeader, s.Secret)
	res, err := ttsEventsClient.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("Node's speech events: HTTP %d", res.StatusCode)
	}
	return res.Body, nil
}
