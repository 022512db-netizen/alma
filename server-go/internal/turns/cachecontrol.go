package turns

import (
	"bytes"
	"io"
	"net/http"
	"regexp"
	"sync"

	"github.com/yetone/alma/server-go/ai/providerutils"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// CacheControlFallback is electron/cacheControlFallback.ts's
// wrapFetchWithCacheControlFallback: Alma marks the system prompt and the
// last messages with cache_control (PROMPT_CACHE_PROVIDER_OPTIONS
// .openaiCompatible), which a strict OpenAI-compatible upstream refuses
// (Mistral through Magpie: 422 "messages[0].system.cache_control — Extra
// inputs are not permitted"). A request that carried the marker and got a
// 4xx whose body names it is sent once more without it, and that endpoint
// and model get none from then on (until the server restarts).
//
// Wrapped around the custom provider's fetch (server.ts getAIModel and
// ai-model.ts getRawAIModel, inside wrapFetchWithStreamUsageFallback) and a
// plugin's openai-compatible fetch (getAIModelForPluginProvider).
func CacheControlFallback(next providerutils.FetchFunc) providerutils.FetchFunc {
	return func(req *http.Request) (*http.Response, error) {
		// typeof init?.body !== 'string': nothing to parse.
		if req.Body == nil || req.Body == http.NoBody {
			return next(req)
		}
		raw, err := io.ReadAll(req.Body)
		req.Body.Close()
		if err != nil {
			return nil, err
		}
		v, perr := jsonx.Parse(raw)
		o, isObj := jsonx.AsObject(v)
		if perr != nil || !isObj {
			return next(withBody(req, raw))
		}
		if _, ok := o.Val("messages").([]any); !ok {
			return next(withBody(req, raw))
		}
		key := cacheControlKey(req, o.Val("model"))
		if cacheControlRefused(key) {
			if stripCacheControl(o) {
				return next(withBody(req, jsonx.Marshal(o)))
			}
			return next(withBody(req, raw))
		}
		res, err := next(withBody(req.Clone(req.Context()), raw))
		if err != nil || res.StatusCode < 400 || res.StatusCode >= 500 {
			return res, err
		}
		// res.clone().text().catch(() => ''): the answer goes back readable.
		text, rerr := io.ReadAll(res.Body)
		res.Body.Close()
		res.Body = io.NopCloser(bytes.NewReader(text))
		if rerr != nil || !cacheControlRe.Match(text) || !stripCacheControl(o) {
			return res, nil
		}
		cacheControlRefuse(key)
		return next(withBody(req.Clone(req.Context()), jsonx.Marshal(o)))
	}
}

var cacheControlRe = regexp.MustCompile(`(?i)cache_control`)

var (
	cacheControlMu       sync.Mutex
	cacheControlRefusals = map[string]bool{}
)

// cacheControlKey is endpointKey: the URL and the body's model (a string,
// else "").
func cacheControlKey(req *http.Request, model any) string {
	m, _ := model.(string)
	return req.URL.String() + "\x00" + m
}

func cacheControlRefused(key string) bool {
	cacheControlMu.Lock()
	defer cacheControlMu.Unlock()
	return cacheControlRefusals[key]
}

func cacheControlRefuse(key string) {
	cacheControlMu.Lock()
	cacheControlRefusals[key] = true
	cacheControlMu.Unlock()
}

// resetCacheControlRefusals is resetCacheControlRefusals (tests).
func resetCacheControlRefusals() {
	cacheControlMu.Lock()
	clear(cacheControlRefusals)
	cacheControlMu.Unlock()
}

// stripCacheControl removes every cache_control from the body's messages
// (on a message and on its content parts); whether there was any.
func stripCacheControl(body *jsonx.Object) bool {
	msgs, ok := body.Val("messages").([]any)
	if !ok {
		return false
	}
	found := false
	for _, m := range msgs {
		mo, ok := jsonx.AsObject(m)
		if !ok {
			continue
		}
		if mo.Has("cache_control") {
			mo.Delete("cache_control")
			found = true
		}
		content, ok := mo.Val("content").([]any)
		if !ok {
			continue
		}
		for _, part := range content {
			if po, ok := jsonx.AsObject(part); ok && po.Has("cache_control") {
				po.Delete("cache_control")
				found = true
			}
		}
	}
	return found
}
