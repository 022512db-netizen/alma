package providers

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// colKind is how Drizzle maps a providers column (electron/database-schema.ts).
type colKind int

const (
	kText colKind = iota
	kJSON         // text({ mode: 'json' }): JSON.parse / JSON.stringify
	kBool         // integer({ mode: 'boolean' }): Number(v) === 1 / v ? 1 : 0
	// kKeyRoutes is a JSON column of per-model API keys, each sealed
	// (electron/provider-key-routes.ts): read, each route's key is blanked
	// (publicKeyRoutes); a write is sealed first (G402 sealedKeyRoutes).
	kKeyRoutes
)

type column struct {
	key     string // the property name (camelCase)
	name    string // the SQL column
	kind    colKind
	notNull bool
}

// columns in schema order: the order Drizzle's select() puts the keys in.
var columns = []column{
	{"id", "id", kText, true},
	{"name", "name", kText, true},
	{"type", "type", kText, true},
	{"models", "models", kJSON, true},
	{"availableModels", "available_models", kJSON, true},
	{"apiKey", "api_key", kText, true},
	{"baseURL", "base_url", kText, false},
	{"apiVersion", "api_version", kText, false},
	{"isResponseAPI", "is_response_api", kBool, false},
	{"useMaxCompletionTokens", "use_max_completion_tokens", kBool, false},
	{"customHeaders", "custom_headers", kText, false},
	{"imageGenerationMode", "image_generation_mode", kText, false},
	{"apiFormat", "api_format", kText, false},
	{"acpCommand", "acp_command", kText, false},
	{"acpArgs", "acp_args", kJSON, false},
	{"acpEnv", "acp_env", kJSON, false},
	{"acpMcpServerIds", "acp_mcp_server_ids", kJSON, false},
	{"acpAuthMethodId", "acp_auth_method_id", kText, false},
	{"acpApiProviderId", "acp_api_provider_id", kText, false},
	{"acpModelMapping", "acp_model_mapping", kJSON, false},
	{"copilotAccountId", "copilot_account_id", kText, false},
	{"icon", "icon", kText, false},
	{"keyRoutes", "key_routes", kKeyRoutes, false},
	{"enabled", "enabled", kBool, true},
	{"createdAt", "created_at", kText, true},
	{"updatedAt", "updated_at", kText, true},
}

var columnByKey = func() map[string]column {
	m := map[string]column{}
	for _, c := range columns {
		m[c.key] = c
	}
	return m
}()

var selectList = func() string {
	names := make([]string, len(columns))
	for i, c := range columns {
		names[i] = `"` + c.name + `"`
	}
	return strings.Join(names, ", ")
}()

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// errCorrupt marks a stored value Drizzle would throw on (a JSON column
// that does not parse): Node answers that with a V8 message, so defer.
var errCorrupt = errors.New("providers: corrupt row")

// queryRows runs a select of every column and maps the rows as Drizzle does.
func queryRows(ctx context.Context, q querier, where string, args ...any) ([]*jsonx.Object, error) {
	rows, err := q.QueryContext(ctx, `select `+selectList+` from "providers"`+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*jsonx.Object
	for rows.Next() {
		vals := make([]any, len(columns))
		ptrs := make([]any, len(columns))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		o := jsonx.NewObject()
		for i, c := range columns {
			v, err := fromDriver(c, vals[i])
			if err != nil {
				return nil, err
			}
			o.Set(c.key, v)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func fromDriver(c column, v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	switch c.kind {
	case kBool:
		switch x := v.(type) {
		case int64:
			return x == 1, nil
		case float64:
			return x == 1, nil
		case string:
			return jsonx.StringToNumber(x) == 1, nil
		case []byte:
			return jsonx.StringToNumber(string(x)) == 1, nil
		}
		return nil, errCorrupt
	case kJSON, kKeyRoutes:
		s, ok := asText(v)
		if !ok {
			return nil, errCorrupt
		}
		p, err := jsonx.Parse([]byte(s))
		if err != nil {
			return nil, errCorrupt
		}
		if c.kind == kKeyRoutes {
			return publicKeyRoutes(p), nil
		}
		return p, nil
	}
	s, ok := asText(v)
	if !ok {
		// A number in a TEXT column (SQLite keeps it when it was bound as
		// one); better-sqlite3 would hand back a JS number.
		switch x := v.(type) {
		case int64:
			return float64(x), nil
		case float64:
			return x, nil
		}
		return nil, errCorrupt
	}
	return s, nil
}

func asText(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case []byte:
		return string(x), true
	}
	return "", false
}

// allProviders is databaseService.getAllProviders().
func allProviders(ctx context.Context, q querier) ([]*jsonx.Object, error) {
	return queryRows(ctx, q, ` order by "providers"."created_at" desc`)
}

// providerByID is getProviderByIdFromDatabaseOnly (nil when absent).
func providerByID(ctx context.Context, q querier, id string) (*jsonx.Object, error) {
	rows, err := queryRows(ctx, q, ` where "providers"."id" = ?`, id)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

// ByID is getProviderByIdFromDatabaseOnly for other packages (nil when
// absent; an error for a row Drizzle would throw on).
func ByID(ctx context.Context, db *sql.DB, id string) (*jsonx.Object, error) {
	return providerByID(ctx, db, id)
}

// toDriver maps a JS value for column c as Drizzle + better-sqlite3 bind
// it. ok=false when Node would throw (better-sqlite3 cannot bind a
// boolean or an object into a text column, NOT NULL) or would store
// something this port does not reproduce (a number in a text column).
func toDriver(c column, v any) (any, bool) {
	if v == nil {
		if c.notNull {
			return nil, false
		}
		return nil, true
	}
	switch c.kind {
	case kBool:
		if jsonx.Truthy(v) {
			return int64(1), true
		}
		return int64(0), true
	case kJSON:
		return jsonx.MarshalString(v), true
	case kKeyRoutes:
		return nil, false // a raw value is never bound: sealedKeyRoutes seals it first (G402)
	}
	s, ok := v.(string)
	return s, ok
}

// NormalizeEnabledModelIds is electron/enabledModelIds.ts (for the data import).
func NormalizeEnabledModelIds(models any) []any { return normalizeEnabledModelIds(models) }

// normalizeEnabledModelIds is electron/enabledModelIds.ts.
func normalizeEnabledModelIds(models any) []any {
	arr, ok := models.([]any)
	out := []any{}
	if !ok {
		return out
	}
	seen := map[string]bool{}
	for _, m := range arr {
		id := ""
		switch x := m.(type) {
		case string:
			id = x
		case *jsonx.Object:
			if v, has := x.Get("id"); has && v != nil {
				id = jsonx.ToString(v)
			}
		}
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// validModels keeps `m && typeof m.id === 'string' && m.id.length > 0`.
// Arrays and strings have no id, so only objects pass.
func validModels(list []any) []any {
	out := []any{}
	for _, m := range list {
		if o, ok := jsonx.AsObject(m); ok {
			if id, _ := o.Val("id").(string); id != "" {
				out = append(out, o)
			}
		}
	}
	return out
}

// stripAvailableModels is what broadcastProviderSync sends: the row
// without availableModels.
func stripAvailableModels(row *jsonx.Object) *jsonx.Object {
	c := row.Clone()
	c.Delete("availableModels")
	return c
}

// publicKeyRoutes is provider-key-routes.ts's: each route object's apiKey
// blanked in place and hasKey set after it; anything else as it is.
func publicKeyRoutes(v any) any {
	arr, ok := v.([]any)
	if !ok {
		return v
	}
	out := make([]any, len(arr))
	for i, r := range arr {
		o, ok := r.(*jsonx.Object)
		if !ok {
			out[i] = r
			continue
		}
		m := jsonx.NewObject()
		for _, k := range o.Keys() {
			if k == "apiKey" {
				m.Set(k, "")
			} else {
				m.Set(k, o.Val(k))
			}
		}
		key, _ := o.Val("apiKey").(string)
		m.Set("hasKey", key != "")
		out[i] = m
	}
	return out
}
