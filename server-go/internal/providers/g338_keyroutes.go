package providers

// G338: per-model API keys (electron/provider-key-routes.ts,
// alma-releases#894) where Go builds a provider's model. A provider may
// hold key routes: a request for a model takes the first route listing it
// exactly, else the first whose pattern (`*` wildcard, case-insensitive)
// matches it, else the provider's own key. Node's getRawAIModel and the
// turn's getAIModel swap the route's key in (providerForModel); the Go
// turn, completions and tool-model builds sent the provider's own key
// instead, so a gateway with a key per model family answered 401 for every
// model on a route.
//
// A route's key is sealed as the secrets table seals its values, with the
// keychain key the server is given (ALMA_SAFE_STORAGE_KEY), so Go opens it
// as G332 opens a secret.

import (
	"database/sql"
	"errors"
	"regexp"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/secrets"
)

// KeyRoutesKey gives ALMA_SAFE_STORAGE_KEY (the server sets it; nil: no
// key, so a sealed route key does not open).
var KeyRoutesKey func() string

// ErrKeyRouteNodeOnly: the route's key is one only Node opens (Electron
// Alma's safeStorage, bytes that are not UTF-8).
var ErrKeyRouteNodeOnly = errors.New("providers: the per-model key is opened by Node")

type keyRoute struct {
	id, name string // G402
	apiKey   string
	models   []string
	patterns []string
}

// keyRouteStrings is provider-key-routes.ts strings: trimmed, non-empty,
// first of each.
func keyRouteStrings(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	var out []string
	for _, x := range arr {
		str, _ := x.(string)
		str = jsonx.TrimJS(str)
		if str == "" {
			continue
		}
		dup := false
		for _, o := range out {
			if o == str {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, str)
		}
	}
	return out
}

// parseKeyRoutes is parseKeyRoutes: the routes a stored value holds
// (anything malformed dropped).
func parseKeyRoutes(v any) []keyRoute {
	if str, ok := v.(string); ok {
		p, err := jsonx.Parse([]byte(str))
		if err != nil {
			return nil
		}
		v = p
	}
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	var out []keyRoute
	seen := map[string]bool{}
	for _, e := range arr {
		o, ok := jsonx.AsObject(e)
		if !ok {
			continue
		}
		id, _ := o.Val("id").(string)
		id = jsonx.TrimJS(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		key, _ := o.Val("apiKey").(string)
		name, _ := o.Val("name").(string)
		out = append(out, keyRoute{id: id, name: jsonx.TrimJS(name), apiKey: jsonx.TrimJS(key), models: keyRouteStrings(o.Val("models")), patterns: keyRouteStrings(o.Val("modelPatterns"))})
	}
	return out
}

// keyRouteGlob is globMatch: `*` is any run of characters (not a line
// terminator, as JS's `.`), the rest literal, case-insensitive.
func keyRouteGlob(pattern, model string) bool {
	parts := strings.Split(pattern, "*")
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}
	re, err := regexp.Compile(`(?i)^` + strings.Join(parts, `[^\n\r\x{2028}\x{2029}]*`) + `$`)
	return err == nil && re.MatchString(model)
}

// keyRouteFor is keyRouteFor: an exact listing first, then a pattern.
func keyRouteFor(v any, modelID string) *keyRoute {
	if modelID == "" {
		return nil
	}
	list := parseKeyRoutes(v)
	for i := range list {
		for _, m := range list[i].models {
			if m == modelID {
				return &list[i]
			}
		}
	}
	for i := range list {
		for _, p := range list[i].patterns {
			if keyRouteGlob(p, modelID) {
				return &list[i]
			}
		}
	}
	return nil
}

// KeyRoutesOf is the provider's key_routes column (null when it cannot be
// read: a database from before the column).
func KeyRoutesOf(db *sql.DB, providerID string) sql.NullString {
	var v sql.NullString
	if db == nil || db.QueryRow(`SELECT key_routes FROM providers WHERE id = ?`, providerID).Scan(&v) != nil {
		return sql.NullString{}
	}
	return v
}

// ModelAPIKey is providerForModel's key: the provider's apiKey, or the key
// of the route modelID takes when it opens. keyRoutes is the key_routes
// column. An error is ErrKeyRouteNodeOnly, or the column's JSON not
// parsing (drizzle's read throws in Node).
func ModelAPIKey(apiKey string, keyRoutes sql.NullString, modelID string) (string, error) {
	if !keyRoutes.Valid || keyRoutes.String == "" {
		return apiKey, nil
	}
	v, err := jsonx.Parse([]byte(keyRoutes.String))
	if err != nil {
		return "", err
	}
	if !jsonx.Truthy(v) {
		return apiKey, nil
	}
	r := keyRouteFor(v, modelID)
	if r == nil {
		return apiKey, nil
	}
	var ss []byte
	if KeyRoutesKey != nil {
		ss = secrets.Key(KeyRoutesKey())
	}
	key, err := secrets.OpenKey(ss, r.apiKey)
	if err != nil {
		if secrets.IsNodeOnly(err) {
			return "", ErrKeyRouteNodeOnly
		}
		return apiKey, nil
	}
	if key == "" {
		return apiKey, nil
	}
	return key, nil
}
