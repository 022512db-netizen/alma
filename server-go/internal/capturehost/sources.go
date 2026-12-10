package capturehost

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Source is one of the native app's capture sources (desktopCapturer's).
type Source struct {
	ID, Name, DisplayID string
}

// sourcesTimeout is listNativeCaptureSources' AbortSignal.timeout.
const sourcesTimeout = 5 * time.Second

// Sources is listNativeCaptureSources: the native app's screens and
// windows of types ("screen", "window"); none without a host, or on any
// failure.
func (s *Service) Sources(ctx context.Context, types []string) []Source {
	s.mu.Lock()
	h := s.host
	s.mu.Unlock()
	if h == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, sourcesTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.url+"/sources?types="+url.QueryEscape(strings.Join(types, ",")), nil)
	if err != nil {
		return nil
	}
	req.Header.Set(TokenHeader, h.token)
	res, err := s.client().Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return nil
	}
	v, err := jsonx.Parse(b)
	if err != nil {
		return nil
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil
	}
	list, _ := o.Val("sources").([]any)
	var out []Source
	for _, e := range list {
		so, _ := jsonx.AsObject(e)
		if so == nil {
			continue
		}
		id, ok := so.Val("id").(string)
		if !ok {
			continue
		}
		name, _ := so.Val("name").(string)
		did, _ := so.Val("display_id").(string)
		out = append(out, Source{ID: id, Name: name, DisplayID: did})
	}
	return out
}
