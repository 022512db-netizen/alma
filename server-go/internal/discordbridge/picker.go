package discordbridge

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G21c: the /model picker (DiscordBridge's buildProviderSelectMenu,
// buildModelSelectMenu, handleComponentInteraction; model-picker-
// providers.ts) answered from Go while Node's plugin provider registry is
// empty: the database providers are then all the picker lists. With a
// plugin provider, or ALMA_NODE_DC_PICKER=1, they are Node's.
const EnvNodePicker = "ALMA_NODE_DC_PICKER"

// errPickerNode: Node is to answer this call.
var errPickerNode = errors.New("picker: Node's")

// pickerInGo is whether the picker's answers are Go's now: the bot is
// Go's (Node's own DiscordBot takes no component sends from the brain).
func (b *Bot) pickerInGo() bool {
	cfg := b.s.cfg
	return b.own != nil && inGo(EnvNodePicker) && cfg.DB != nil && cfg.PluginsEmpty != nil && cfg.PluginsEmpty()
}

func (b *Bot) pickerCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(b.ctx, 30*time.Second)
}

// pickerProv is a ModelPickerProvider of the database.
type pickerProv struct {
	id, name, typ string
	models        []string
}

// pickerModels is parseDbProviderModels over drizzle's json column; ok
// false for a value Go would read otherwise.
func pickerModels(text sql.NullString) ([]string, bool) {
	if !text.Valid {
		return []string{}, true
	}
	v, err := jsonx.Parse([]byte(text.String))
	if err != nil {
		return nil, false // drizzle's JSON.parse throws
	}
	if s, isStr := v.(string); isStr {
		if v, err = jsonx.Parse([]byte(s)); err != nil {
			return []string{}, true // the catch: []
		}
		if _, isArr := v.([]any); !isArr {
			return nil, false // JSON.parse's value as it is: Node's
		}
	}
	a, isArr := v.([]any)
	if !isArr {
		return []string{}, true
	}
	out := make([]string, 0, len(a))
	for _, m := range a {
		s, isStr := m.(string)
		if !isStr {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// pickerProviders is listModelPickerProviders() with no plugin provider.
func pickerProviders(ctx context.Context, db *sql.DB) ([]pickerProv, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, name, type, models FROM providers WHERE enabled = 1 ORDER BY created_at DESC`)
	if err != nil {
		return nil, errPickerNode
	}
	defer rows.Close()
	var out []pickerProv
	for rows.Next() {
		var p pickerProv
		var models sql.NullString
		if rows.Scan(&p.id, &p.name, &p.typ, &models) != nil {
			return nil, errPickerNode
		}
		m, ok := pickerModels(models)
		if !ok {
			return nil, errPickerNode
		}
		p.models = m
		out = append(out, p)
	}
	if rows.Err() != nil {
		return nil, errPickerNode
	}
	return out, nil
}

// pickerProvider is getModelPickerProvider(id): nil for none.
func pickerProvider(ctx context.Context, db *sql.DB, id string) (*pickerProv, error) {
	p := pickerProv{id: id}
	var models sql.NullString
	err := db.QueryRowContext(ctx, `SELECT name, type, models FROM providers WHERE id = ?`, id).Scan(&p.name, &p.typ, &models)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errPickerNode
	}
	m, ok := pickerModels(models)
	if !ok {
		return nil, errPickerNode
	}
	p.models = m
	return &p, nil
}

// fits is @discordjs/builders' 1..100 UTF-16 units for a label, value,
// description or custom id (a builder that throws: the menu is []).
func fits(s string) bool { n := utf16Len(s); return n >= 1 && n <= 100 }

// providerMenu is buildProviderSelectMenu: one action row with the
// providers' select menu, or none.
func (b *Bot) providerMenu(ctx context.Context, db *sql.DB) ([]any, error) {
	ps, err := pickerProviders(ctx, db)
	if err != nil {
		return nil, err
	}
	if len(ps) == 0 {
		return []any{}, nil
	}
	if len(ps) > 25 {
		ps = ps[:25]
	}
	opts := make([]any, 0, len(ps))
	for _, p := range ps {
		if !fits(p.name) || !fits("mp:"+p.id) || !fits(p.typ) {
			return []any{}, nil
		}
		opts = append(opts, obj("label", p.name, "value", "mp:"+p.id, "description", p.typ))
	}
	menu := obj("type", float64(3), "custom_id", "model_provider_select", "placeholder", "Select a provider...", "options", opts)
	return []any{obj("type", float64(1), "components", []any{menu})}, nil
}

// modelMenu is buildModelSelectMenu: the models' select menu and the back
// button, the models cached for the selection.
func (b *Bot) modelMenu(providerID string, models []string) []any {
	b.mu.Lock()
	if b.pickCache == nil {
		b.pickCache = map[string][]string{}
	}
	b.pickCache[providerID] = models
	b.mu.Unlock()
	if len(models) > 25 {
		models = models[:25]
	}
	opts := make([]any, 0, len(models))
	for i, m := range models {
		label := m
		if utf16Len(m) > 100 {
			label = cut16(m, 97) + "..."
		}
		value := "ms:" + providerID + ":" + strconv.Itoa(i)
		if !fits(label) || !fits(value) {
			return []any{}
		}
		opts = append(opts, obj("label", label, "value", value))
	}
	menu := obj("type", float64(3), "custom_id", "model_select", "placeholder", "Select a model...", "options", opts)
	back := obj("type", float64(2), "custom_id", "model_back", "label", "Back to providers", "style", float64(2))
	return []any{obj("type", float64(1), "components", []any{menu}), obj("type", float64(1), "components", []any{back})}
}

// sendModelMenu is the 'model-menu' call: the /model command's answer.
// ok false: Node's.
func (b *Bot) sendModelMenu(channelID, currentModel string) (ok bool, err error) {
	if !b.pickerInGo() {
		return false, nil
	}
	db, err := b.db()
	if err != nil {
		return false, nil
	}
	ctx, cancel := b.pickerCtx()
	comps, err := b.providerMenu(ctx, db)
	cancel()
	if err != nil {
		return false, nil
	}
	if len(comps) > 0 {
		_, err = b.botCall("sendMessageWithComponents", channelID, "🤖 Current model: "+currentModel+"\n\nSelect a provider to browse models:", comps)
		return true, err
	}
	_, err = b.sendDedup(channelID, "🤖 Current model: "+currentModel+"\n\nNo providers configured.", "")
	return true, err
}

// parseIntJS is parseInt(s, 10): ok false for NaN.
func parseIntJS(s string) (int, bool) {
	s = strings.TrimLeftFunc(s, jsWhite)
	neg := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		neg = s[0] == '-'
		s = s[1:]
	}
	n, digits := 0, 0
	for _, c := range s {
		if c < '0' || c > '9' {
			break
		}
		if n < 1<<40 {
			n = n*10 + int(c-'0')
		}
		digits++
	}
	if digits == 0 {
		return 0, false
	}
	if neg {
		n = -n
	}
	return n, true
}

// jsWhite is a character String.prototype.trim and parseInt skip.
func jsWhite(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\v', '\f', '\r', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// errorSelection is handleComponentInteraction's catch.
var errorSelection = obj("content", "❌ Error processing selection")

// component is handleComponentInteraction(actionId): {content,
// components?}, nil for none; errPickerNode: Node's.
func (b *Bot) component(actionID string) (*jsonx.Object, error) {
	if !b.pickerInGo() {
		return nil, errPickerNode
	}
	db, err := b.db()
	if err != nil {
		return nil, errPickerNode
	}
	ctx, cancel := b.pickerCtx()
	defer cancel()
	providerMenu := func() ([]any, error) { return b.providerMenu(ctx, db) }
	switch {
	case strings.HasPrefix(actionID, "mp:"):
		p, err := pickerProvider(ctx, db, actionID[3:])
		if err != nil {
			return nil, err
		}
		if p == nil {
			return obj("content", "❌ Provider not found"), nil
		}
		if len(p.models) == 0 {
			comps, err := providerMenu()
			if err != nil {
				return nil, err
			}
			return obj("content", "📦 "+p.name+" has no enabled models.", "components", comps), nil
		}
		return obj("content", "📦 **"+p.name+"** — Select a model:", "components", b.modelMenu(actionID[3:], p.models)), nil
	case strings.HasPrefix(actionID, "ms:"):
		rest := actionID[3:]
		i := strings.LastIndex(rest, ":")
		if i < 0 {
			return obj("content", "❌ Invalid selection"), nil
		}
		providerID := rest[:i]
		idx, isNum := parseIntJS(rest[i+1:])
		b.mu.Lock()
		cached, has := b.pickCache[providerID]
		b.mu.Unlock()
		// NaN passes the bounds test: cachedModels[NaN] is undefined.
		if !has || isNum && (idx < 0 || idx >= len(cached)) {
			return obj("content", "❌ Session expired, use /model again"), nil
		}
		modelID := "undefined"
		if isNum {
			modelID = cached[idx]
		}
		full := providerID + ":" + modelID
		if b.s.cfg.MutateSettings == nil {
			return nil, errPickerNode
		}
		bad := errors.New("primitive")
		err := b.s.cfg.MutateSettings(ctx, func(s *jsonx.Object) error {
			dc := s.Val("discord")
			if _, isArr := dc.([]any); isArr {
				return nil // a property on an array: JSON.stringify drops it
			}
			if !jsonx.Truthy(dc) {
				dc = jsonx.NewObject()
				s.Set("discord", dc)
			}
			o, ok := jsonx.AsObject(dc)
			if !ok || o == nil {
				return bad // a property set on a primitive throws (strict mode)
			}
			o.Set("defaultModel", full)
			return nil
		})
		if errors.Is(err, bad) {
			return errorSelection, nil
		}
		if err != nil {
			return nil, errPickerNode
		}
		comps, err := providerMenu()
		if err != nil {
			return nil, err
		}
		return obj("content", "✅ Model switched to: **"+full+"**\n\nSelect a provider to change again:", "components", comps), nil
	case actionID == "model_back":
		s := b.settings()
		current := or(get(s, "discord", "defaultModel"), get(s, "chat", "defaultModel"), "Not set")
		comps, err := providerMenu()
		if err != nil {
			return nil, err
		}
		return obj("content", "🤖 Current model: "+jsonx.ToString(current)+"\n\nSelect a provider to browse models:", "components", comps), nil
	}
	return nil, nil
}
