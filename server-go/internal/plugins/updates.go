package plugins

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

// RegistryURL is pluginManager.MARKETPLACE_REGISTRY_URL.
var RegistryURL = func() string {
	if u := os.Getenv("ALMA_TEST_PLUGIN_REGISTRY_URL"); u != "" {
		return u
	}
	return defaultRegistryURL
}()

const defaultRegistryURL = "https://raw.githubusercontent.com/yetone/alma-plugins/main/registry.json"

// RegistryMirrors maps a registry URL to the same file through jsDelivr,
// fetched when the URL fails or answers an error: raw.githubusercontent.com
// does not connect from some networks (yetone/alma-releases#964). Node has
// no mirror; ALMA_NODE_PLUGIN_REGISTRY_NO_MIRROR=1 turns it off.
var RegistryMirrors = map[string]string{
	defaultRegistryURL: "https://cdn.jsdelivr.net/gh/yetone/alma-plugins@main/registry.json",
}

// registryFetch is netFetch of RegistryURL, then of its mirror.
func (s *Service) registryFetch(ctx context.Context) (*providers.FetchResult, error) {
	res, err := s.netFetch(ctx, RegistryURL)
	mirror := RegistryMirrors[RegistryURL]
	if mirror == "" || os.Getenv("ALMA_NODE_PLUGIN_REGISTRY_NO_MIRROR") == "1" || errors.Is(err, providers.ErrUnportedFetch) || (err == nil && res.OK()) || ctx.Err() != nil {
		return res, err
	}
	if err != nil {
		log.Printf("[Plugins] Failed to fetch marketplace registry: %v; trying its mirror", err)
	} else {
		log.Printf("[Plugins] Failed to fetch marketplace registry: %d; trying its mirror", res.Status)
	}
	mres, merr := s.netFetch(ctx, mirror)
	if merr != nil || !mres.OK() {
		return res, err
	}
	return mres, nil
}

// regEntry is one fetchMarketplaceRegistry value: version is the entry's
// raw value (nil: undefined is absent, see hasVersion); url the template
// `${repository}/tree/main/${path}`, sure=false when String() of a field
// is an object's.
type regEntry struct {
	version    any
	hasVersion bool
	url        string
	sure       bool
}

// templ is `${v}` for a JSON value (has=false: undefined).
func templ(v any, has bool) (string, bool) {
	if !has {
		return "undefined", true
	}
	switch x := v.(type) {
	case nil:
		return "null", true
	case string:
		return x, true
	case bool, float64:
		return jsonx.ToString(x), true
	}
	return "", false
}

// registry is fetchMarketplaceRegistry: a failed fetch or a body Node
// cannot iterate is an empty registry, as Node logs and carries on.
// httpx.ErrDefer: a fetch this port does not reproduce, or plugins given
// as a string (for…of over its characters).
func (s *Service) registry(ctx context.Context) (map[string]regEntry, error) {
	reg := map[string]regEntry{}
	res, err := s.registryFetch(ctx)
	if errors.Is(err, providers.ErrUnportedFetch) {
		return nil, httpx.DeferBecause("registry fetch")
	}
	if err != nil {
		log.Printf("[Plugins] Failed to fetch marketplace registry: %v", err)
		return reg, nil
	}
	if !res.OK() {
		log.Printf("[Plugins] Failed to fetch marketplace registry: %d", res.Status)
		return reg, nil
	}
	v, ok := res.JSON()
	if !ok {
		return reg, nil
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return reg, nil
	}
	switch list := o.Val("plugins").(type) {
	case string:
		return nil, httpx.ErrDefer
	case []any:
		for _, el := range list {
			if el == nil {
				break // null.repository: TypeError, caught; the entries so far stay
			}
			p, ok := jsonx.AsObject(el)
			if !ok {
				continue
			}
			id, ok := p.Val("id").(string)
			if !ok {
				continue
			}
			rv, rh := p.Get("repository")
			pv, ph := p.Get("path")
			rs, ok1 := templ(rv, rh)
			ps, ok2 := templ(pv, ph)
			ver, hv := p.Get("version")
			reg[id] = regEntry{version: ver, hasVersion: hv, url: rs + "/tree/main/" + ps, sure: ok1 && ok2}
		}
	}
	return reg, nil
}

// compareVersions is pluginManager.compareVersions.
func compareVersions(v1, v2 string) int {
	split := func(v string) []float64 {
		v = strings.TrimPrefix(v, "v")
		var out []float64
		for _, p := range strings.Split(v, ".") {
			out = append(out, jsonx.StringToNumber(p))
		}
		return out
	}
	a, b := split(v1), split(v2)
	at := func(x []float64, i int) float64 {
		if i >= len(x) || math.IsNaN(x[i]) {
			return 0
		}
		return x[i]
	}
	for i := 0; i < max(len(a), len(b)); i++ {
		p1, p2 := at(a, i), at(b, i)
		if p1 < p2 {
			return -1
		}
		if p1 > p2 {
			return 1
		}
	}
	return 0
}

// latestFromGitHub is fetchLatestVersionFromGitHub: the manifest's raw
// version (nil, false where Node returns null or undefined).
func (s *Service) latestFromGitHub(ctx context.Context, url string) (any, bool, error) {
	ref, ok, sure := parseGitHubURL(url)
	if !sure {
		return nil, false, httpx.ErrDefer
	}
	if !ok {
		return nil, false, nil
	}
	p := ""
	if ref.path != "" {
		p = ref.path + "/"
	}
	res, err := s.netFetch(ctx, fmt.Sprintf("%s/%s/%s/%s/%smanifest.json", RawBase, ref.owner, ref.repo, ref.branch, p))
	if errors.Is(err, providers.ErrUnportedFetch) {
		return nil, false, httpx.DeferBecause("manifest fetch")
	}
	if err != nil || !res.OK() {
		return nil, false, nil
	}
	v, ok := res.JSON()
	if !ok {
		return nil, false, nil
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil, false, nil
	}
	v, has := o.Get("version")
	return v, has, nil
}

// candidate is one plugin checkForUpdates walks: its id, its version and
// its in-memory installUrl.
type candidate struct {
	id, version string
	installURL  any
}

// check is checkForUpdates over the plugins in the host's map order.
// httpx.ErrDefer: an outcome this port does not reproduce (a truthy
// non-string version, which throws in Node).
func (s *Service) check(ctx context.Context, plugins []candidate) ([]any, error) {
	reg, err := s.registry(ctx)
	if err != nil {
		return nil, err
	}
	updates := []any{}
	for _, p := range plugins {
		var latest any
		var hasLatest bool
		source := ""
		if e, ok := reg[p.id]; ok {
			if !e.sure {
				return nil, httpx.ErrDefer
			}
			latest, hasLatest, source = e.version, e.hasVersion, e.url
		} else if u, ok := p.installURL.(string); ok && isGitHubURL(u) {
			if latest, hasLatest, err = s.latestFromGitHub(ctx, u); err != nil {
				return nil, err
			}
			source = u
		}
		if !hasLatest || !jsonx.Truthy(latest) || source == "" {
			continue
		}
		lv, ok := latest.(string)
		if !ok {
			return nil, httpx.ErrDefer
		}
		if compareVersions(p.version, lv) < 0 {
			u := jsonx.NewObject()
			u.Set("pluginId", p.id)
			u.Set("currentVersion", p.version)
			u.Set("latestVersion", lv)
			u.Set("updateSource", source)
			updates = append(updates, u)
		}
	}
	return updates, nil
}

// Checker timing (startPluginUpdateChecker): first check after 20s, then
// every 30 minutes.
var (
	checkerDelay    = 20 * time.Second
	checkerInterval = 30 * time.Minute
)

// Run is startPluginUpdateChecker, which Node skips when the Go server
// owns the checks (ALMA_GO_PLUGIN_UPDATES): each round computes the
// updates and hands them to the host, which keeps them as knownUpdates
// and broadcasts plugin_updates_available. A round Go cannot vouch for
// asks the host to run checkForUpdates itself.
func (s *Service) Run(ctx context.Context, ready func(context.Context) error) {
	if ready != nil {
		if err := ready(ctx); err != nil {
			return
		}
	}
	t := time.NewTimer(checkerDelay)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.checkRound(ctx)
		t.Reset(checkerInterval)
	}
}

func (s *Service) checkRound(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.state(ForRead(ForCheck(ctx)))
	if err == nil && !st.initialized {
		err = httpx.ErrDefer
	}
	var updates []any
	if err == nil {
		var cands []candidate
		if cands, err = st.candidates(); err == nil {
			updates, err = s.check(ctx, cands)
		}
	}
	if err == nil {
		a := jsonx.NewObject()
		a.Set("updates", updates)
		if _, err = s.op(ForCheck(ctx), "set-updates", a); err == nil {
			s.updates = updates
			return
		}
	}
	if !errors.Is(err, httpx.ErrDefer) {
		log.Printf("[Plugins] Scheduled update check failed: %v", err)
		return
	}
	why := httpx.DeferWhy(err)
	if why == "" {
		why = "update check"
	}
	o, err := s.op(httpx.WithDeferWhy(ctx, why), "check-updates", nil) // G363: the wake says why
	if err != nil {
		log.Printf("[Plugins] Scheduled update check failed: %v", err)
		return
	}
	if list, ok := o.Val("updates").([]any); ok {
		s.updates = list
	}
}

// netFetch is networkFetch(url) with the stored network settings, the
// "system" proxy resolved in Go (G363): under it every update round used
// to defer, and its check-updates fallback woke Node each half hour.
func (s *Service) netFetch(ctx context.Context, url string) (*providers.FetchResult, error) {
	return providers.NetFetchVia(ctx, s.DB, s.ResolveSystemProxy, url, nil)
}
