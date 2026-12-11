package modelcaps

import (
	"context"
	"log"
	"math"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/authbase"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// stringList is the catalog's stringList: an array's strings, or a
// comma-separated string, trimmed and lowered.
func stringList(v any) []string {
	switch x := v.(type) {
	case []any:
		var out []string
		for _, e := range x {
			if s, ok := e.(string); ok {
				out = append(out, jsLower(trimJS(s)))
			}
		}
		return out
	case string:
		var out []string
		for _, s := range strings.Split(x, ",") {
			if s = jsLower(trimJS(s)); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func has(l []string, s ...string) bool {
	for _, e := range l {
		for _, w := range s {
			if e == w {
				return true
			}
		}
	}
	return false
}

// number is `typeof v === 'number' ? v : typeof v === 'string' ? Number(v) : NaN`.
func number(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		return jsonx.StringToNumber(x)
	}
	return math.NaN()
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }

// ParseAihubmixCatalog is parseAihubmixModelCatalog, the capabilities of
// each model by its lowered model_id.
func ParseAihubmixCatalog(payload any) map[string]*object {
	models := map[string]*object{}
	root, _ := jsonx.AsObject(payload)
	var rows []any
	if root != nil {
		rows, _ = root.Val("data").([]any)
	}
	for _, raw := range rows {
		m, ok := jsonx.AsObject(raw)
		if !ok {
			continue
		}
		idv, _ := m.Val("model_id").(string)
		id := trimJS(idv)
		if id == "" {
			continue
		}
		features := stringList(m.Val("features"))
		endpoints := stringList(m.Val("endpoints"))
		in := stringList(m.Val("input_modalities"))
		out := stringList(m.Val("output_modalities"))
		types := stringList(m.Val("types"))

		caps := newObject()
		if len(in) > 0 {
			caps.Set("vision", has(in, "image"))
		}
		if len(out) > 0 || len(types) > 0 {
			caps.Set("imageOutput", has(out, "image") || has(types, "image_generation"))
		}
		caps.Set("functionCalling", m.Val("tool_call") == true || has(features, "tools", "function_calling"))
		caps.Set("jsonMode", has(features, "structured_outputs"))
		caps.Set("reasoning", m.Val("reasoning") == true || has(features, "thinking"))
		caps.Set("streaming", has(endpoints, "chat_completions", "responses", "claude_api"))
		f := number(m.Val("context_length"))
		setMaybe(caps, "contextWindow", f, finite(f) && f > 0)
		f = number(m.Val("max_output"))
		setMaybe(caps, "maxOutputTokens", f, finite(f) && f > 0)
		if p, ok := jsonx.AsObject(m.Val("pricing")); ok {
			po := newObject()
			hasPricing := false
			for _, k := range [][2]string{{"input", "input"}, {"output", "output"}, {"cache_read", "cacheRead"}, {"cache_write", "cacheWrite"}} {
				n := number(p.Val(k[0]))
				setMaybe(po, k[1], n, finite(n))
				hasPricing = hasPricing || finite(n)
			}
			if hasPricing {
				caps.Set("pricing", po)
			}
		}
		models[jsLower(id)] = caps
	}
	return models
}

// aihubmixRefresh is refreshCatalog; it keeps the old catalog on failure.
func (c *Catalog) aihubmixRefresh() {
	var models map[string]*object
	var names map[string][2]string
	var resp map[string]bool
	err := func() error {
		if c.Fetch == nil {
			return context.Canceled
		}
		ctx, cancel := context.WithTimeout(context.Background(), aihubmixTimeout)
		defer cancel()
		// The contract suite's mock serves it (ALMA_TEST_AUTH_BASE); never the real host in tests.
		v, err := c.Fetch(ctx, authbase.URL(aihubmixCatalogURL), [][2]string{{"Content-Type", "application/json"}, {"APP-Code", "OJQA1051"}})
		if err != nil {
			return err
		}
		models = ParseAihubmixCatalog(v)
		names = aihubmixNames(v)
		resp = aihubmixResponsesOf(v)
		return nil
	}()
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.ahmFail = c.now()
		log.Printf("[AIHubMix] Detailed model catalog unavailable: %v", err)
		return
	}
	c.ahm, c.ahmNames, c.ahmResp, c.ahmAt, c.ahmFail = models, names, resp, c.now(), time.Time{}
}

// aihubmixCatalog is getAihubmixModelCatalog: a stale catalog is served
// while it refreshes; only a cold start waits (bounded by the fetch's
// timeout, or ctx).
func (c *Catalog) aihubmixCatalog(ctx context.Context) map[string]*object {
	c.mu.Lock()
	now := c.now()
	if c.ahm != nil && now.Sub(c.ahmAt) < aihubmixTTL {
		defer c.mu.Unlock()
		return c.ahm
	}
	inBackoff := !c.ahmFail.IsZero() && now.Sub(c.ahmFail) < aihubmixBackoff
	if c.ahm == nil && inBackoff {
		c.mu.Unlock()
		return nil
	}
	if c.ahmInflight == nil && !(c.ahm != nil && inBackoff) {
		ch := make(chan struct{})
		c.ahmInflight = ch
		go func() {
			c.aihubmixRefresh()
			c.mu.Lock()
			if c.ahmInflight == ch {
				c.ahmInflight = nil
			}
			c.mu.Unlock()
			close(ch)
		}()
	}
	if c.ahm != nil {
		defer c.mu.Unlock()
		return c.ahm
	}
	ch := c.ahmInflight
	c.mu.Unlock()
	select {
	case <-ch:
	case <-ctx.Done():
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ahm
}

// aihubmixMetadata is getAihubmixModelMetadata's capabilities.
func (c *Catalog) aihubmixMetadata(ctx context.Context, id string) *object {
	if id == "" {
		return nil
	}
	return c.aihubmixCatalog(ctx)[jsLower(trimJS(id))]
}

// aihubmixCached is getCachedAihubmixModelMetadata's capabilities.
func (c *Catalog) aihubmixCached(id string) *object {
	if id == "" {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ahm[jsLower(trimJS(id))]
}

// aihubmixNames is parseAihubmixModelCatalog's name (model_name trimmed,
// else the id) and description (desc trimmed) by lowered model_id (G356).
func aihubmixNames(payload any) map[string][2]string {
	out := map[string][2]string{}
	root, _ := jsonx.AsObject(payload)
	var rows []any
	if root != nil {
		rows, _ = root.Val("data").([]any)
	}
	for _, raw := range rows {
		m, ok := jsonx.AsObject(raw)
		if !ok {
			continue
		}
		idv, _ := m.Val("model_id").(string)
		id := trimJS(idv)
		if id == "" {
			continue
		}
		nv, _ := m.Val("model_name").(string)
		name := trimJS(nv)
		if name == "" {
			name = id
		}
		dv, _ := m.Val("desc").(string)
		out[jsLower(id)] = [2]string{name, trimJS(dv)}
	}
	return out
}

// AihubmixMeta is getAihubmixModelMetadata's name and description ("" for
// none); found is false when the catalog has no such model (G356).
func (c *Catalog) AihubmixMeta(ctx context.Context, id string) (name, description string, found bool) {
	if id == "" || c.aihubmixCatalog(ctx) == nil {
		return "", "", false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ahm[jsLower(trimJS(id))] == nil {
		return "", "", false
	}
	e, ok := c.ahmNames[jsLower(trimJS(id))]
	return e[0], e[1], ok
}

// aihubmixResponsesOf is parseAihubmixModelCatalog's endpoints, kept as
// whether they include "responses", by lowered model_id (G370).
func aihubmixResponsesOf(payload any) map[string]bool {
	out := map[string]bool{}
	root, _ := jsonx.AsObject(payload)
	var rows []any
	if root != nil {
		rows, _ = root.Val("data").([]any)
	}
	for _, raw := range rows {
		m, ok := jsonx.AsObject(raw)
		if !ok {
			continue
		}
		idv, _ := m.Val("model_id").(string)
		id := trimJS(idv)
		if id == "" {
			continue
		}
		out[jsLower(id)] = has(stringList(m.Val("endpoints")), "responses")
	}
	return out
}

// AihubmixResponses is getAihubmixModelMetadata(id)?.endpoints
// .includes('responses') === true (G370): getAIModel's aihubmix wire
// choice. It waits for a cold catalog as Node does.
func (c *Catalog) AihubmixResponses(ctx context.Context, id string) bool {
	if id == "" || c.aihubmixCatalog(ctx) == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ahmResp[jsLower(trimJS(id))]
}
