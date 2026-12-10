package capturehost

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ScreenError is NativeScreenError: what the native app's screen routes
// said went wrong (Code "locked" for the lock screen).
type ScreenError struct{ Message, Code string }

func (e *ScreenError) Error() string { return e.Message }

const (
	screenOpenApp   = "Open the Alma app on this computer to stream and control its screen"
	screenUpdateApp = "Update the Alma app on this computer to stream and control its screen"
	screenNoAnswer  = "The Alma app did not answer in time"
)

// ScreenPost is nativeScreenPost answering JSON: POST <url><path> with
// body as JSON, the reply parsed (nil when it is not JSON).
func (s *Service) ScreenPost(ctx context.Context, path string, body any, timeout time.Duration) (any, error) {
	b, _, err := s.screenRaw(ctx, path, body, timeout)
	if err != nil {
		return nil, err
	}
	v, perr := jsonx.Parse(b)
	if perr != nil {
		return nil, nil
	}
	return v, nil
}

// screenRaw is nativeScreenPost: the reply's bytes and headers, or the
// ScreenError it stands for.
func (s *Service) screenRaw(ctx context.Context, path string, body any, timeout time.Duration) ([]byte, http.Header, error) {
	s.mu.Lock()
	h := s.host
	s.mu.Unlock()
	if h == nil {
		return nil, nil, &ScreenError{Message: screenOpenApp}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.url+path, strings.NewReader(jsonx.MarshalString(body)))
	if err != nil {
		return nil, nil, &ScreenError{Message: screenOpenApp}
	}
	req.Header.Set(TokenHeader, h.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := s.client().Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, nil, &ScreenError{Message: screenNoAnswer}
		}
		return nil, nil, &ScreenError{Message: screenOpenApp}
	}
	defer res.Body.Close()
	b, rerr := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if res.StatusCode == http.StatusNotFound {
		return nil, nil, &ScreenError{Message: screenUpdateApp}
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		e := &ScreenError{Message: fmt.Sprintf("The Alma app failed (%d)", res.StatusCode)}
		if v, perr := jsonx.Parse(b); perr == nil {
			if o, _ := jsonx.AsObject(v); o != nil {
				if m, _ := o.Val("error").(string); m != "" {
					e.Message = m
				}
				e.Code, _ = o.Val("code").(string)
			}
		}
		return nil, nil, e
	}
	if rerr != nil {
		if errors.Is(rerr, context.DeadlineExceeded) {
			return nil, nil, &ScreenError{Message: screenNoAnswer}
		}
		return nil, nil, &ScreenError{Message: screenOpenApp}
	}
	return b, res.Header, nil
}
