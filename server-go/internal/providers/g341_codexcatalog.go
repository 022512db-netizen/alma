package providers

// G341: Codex's own model catalog (electron/codex-model-catalog.ts) in Go.
// codex-acp shows its Fast switch and its thinking-depth option only for
// the session's current model, so a Codex model not run yet had no /fast
// and no Reasoning picker. Node's database init backfills both from
// $CODEX_HOME/models_cache.json (backfillCodexAcpFast); with Node parked
// that init never ran, so Go runs the same backfill when it starts alone.

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"regexp"

	"github.com/yetone/alma/server-go/internal/acpsession"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// codexCatalog is CodexCatalog: the slugs with a fast tier, and the
// thinking-depth values each slug takes.
type codexCatalog struct {
	fast   map[string]bool
	effort map[string][]string
}

// CodexCatalogPath is codexCatalogPath(): $CODEX_HOME/models_cache.json,
// ~/.codex when CODEX_HOME is blank.
func CodexCatalogPath(codexHome, home string) string {
	h := jsonx.TrimJS(codexHome)
	if h == "" {
		h = filepath.Join(home, ".codex")
	}
	return filepath.Join(h, "models_cache.json")
}

// readCodexCatalog is readCodexCatalog: empty when there is no readable one.
func readCodexCatalog(file string) codexCatalog {
	out := codexCatalog{fast: map[string]bool{}, effort: map[string][]string{}}
	b, err := os.ReadFile(file)
	if err != nil {
		return out
	}
	var data struct {
		Models []json.RawMessage `json:"models"`
	}
	if json.Unmarshal(b, &data) != nil {
		return out // not JSON, or models not an array
	}
	for _, raw := range data.Models {
		var o map[string]any
		if json.Unmarshal(raw, &o) != nil || o == nil {
			continue
		}
		slug, _ := o["slug"].(string)
		if slug == "" {
			continue
		}
		speed := false
		if arr, ok := o["additional_speed_tiers"].([]any); ok {
			for _, t := range arr {
				if t == "fast" {
					speed = true
				}
			}
		}
		tiers := false
		if arr, ok := o["service_tiers"].([]any); ok {
			for _, t := range arr {
				if m, ok := t.(map[string]any); ok && m["id"] == "priority" {
					tiers = true
				}
			}
		}
		if speed || tiers {
			out.fast[slug] = true
		}
		if arr, ok := o["supported_reasoning_levels"].([]any); ok {
			var values []string
			for _, l := range arr {
				var v any = l
				if m, ok := l.(map[string]any); ok {
					v = m["effort"]
				}
				if str, ok := v.(string); ok && str != "" {
					values = append(values, str)
				}
			}
			if len(values) > 0 {
				out.effort[slug] = values
			}
		}
	}
	return out
}

var codexAcpRe = regexp.MustCompile(`(?i)codex-acp`)

// isCodexAcpCommand is isCodexAcpCommand: the built-in preset, or a
// command or argument naming codex-acp.
func isCodexAcpCommand(command string, args any) bool {
	if command == "" {
		return false
	}
	if codexAcpRe.MatchString(command) {
		return true
	}
	arr, _ := args.([]any)
	for _, a := range arr {
		if str, ok := a.(string); ok && codexAcpRe.MatchString(str) {
			return true
		}
	}
	return false
}

// withCodexCatalog is withCodexCatalog: Fast and the thinking depths the
// catalog gives a model where nothing is known yet (a model that ran a turn
// carries acpEffortLevels, and the live session's answer stands). nil when
// nothing changed.
func withCodexCatalog(models []any, cat codexCatalog) []any {
	if len(cat.fast) == 0 && len(cat.effort) == 0 {
		return nil
	}
	changed := false
	next := make([]any, len(models))
	for i, m := range models {
		next[i] = m
		o, ok := jsonx.AsObject(m)
		if !ok {
			continue
		}
		id, ok := o.Val("id").(string)
		if !ok {
			continue
		}
		var caps *jsonx.Object
		switch c := o.Val("capabilities").(type) {
		case nil:
			caps = jsonx.NewObject()
		case *jsonx.Object:
			caps = c
		default:
			continue // not an object: left as it is
		}
		if jsonx.Truthy(caps.Val("acpEffortLevels")) {
			// Re-derive reasoningLevels when an already-recorded raw list holds a newly supported level (e.g. persistent).
			if len(cat.effort) > 0 {
				if rawArr, ok := caps.Val("acpEffortLevels").([]any); ok {
					if _, hasRL := caps.Val("reasoningLevels").([]any); hasRL {
						var rawLevels []string
						for _, v := range rawArr {
							if str, ok := v.(string); ok {
								rawLevels = append(rawLevels, str)
							}
						}
						if recomputed := acpsession.AlmaEffortLevels(rawLevels); len(recomputed) > 0 && !sameEffortLevels(caps.Val("reasoningLevels"), recomputed) {
							changed = true
							nc := caps.Clone()
							nc.Set("reasoning", true)
							nc.Set("reasoningLevels", strs(recomputed))
							nm := o.Clone()
							nm.Set("capabilities", nc)
							next[i] = nm
						}
					}
				}
			}
			continue
		}
		add := jsonx.NewObject()
		if cat.fast[id] && !jsonx.Truthy(caps.Val("acpFastMode")) {
			add.Set("acpFastMode", true)
		}
		if values, ok := cat.effort[id]; ok {
			// acpEffortCapabilities
			if levels := acpsession.AlmaEffortLevels(values); len(levels) > 0 {
				add.Set("reasoning", true)
				add.Set("reasoningLevels", strs(levels))
				add.Set("acpEffortLevels", strs(values))
			}
		}
		if add.Len() == 0 {
			continue
		}
		changed = true
		nc := caps.Clone()
		for _, k := range add.Keys() {
			nc.Set(k, add.Val(k))
		}
		nm := o.Clone()
		nm.Set("capabilities", nc)
		next[i] = nm
	}
	if !changed {
		return nil
	}
	return next
}

// BackfillCodexCatalog is backfillCodexAcpFast: every ACP provider running
// codex-acp gets the catalog at file written into its stored models (no
// broadcast, as Node's). The ids of the providers updated.
func (s *Service) BackfillCodexCatalog(ctx context.Context, file string) []string {
	db, err := s.db()
	if err != nil {
		return nil
	}
	rows, err := allProviders(ctx, db)
	if err != nil {
		log.Printf("[ACP] Could not backfill Fast from the Codex catalog: %v", err)
		return nil
	}
	var codex []*jsonx.Object
	for _, p := range rows {
		cmd, _ := p.Val("acpCommand").(string)
		if p.Val("type") == "acp" && isCodexAcpCommand(cmd, p.Val("acpArgs")) {
			codex = append(codex, p)
		}
	}
	if len(codex) == 0 {
		return nil
	}
	cat := readCodexCatalog(file)
	if len(cat.fast) == 0 && len(cat.effort) == 0 {
		return nil
	}
	var done []string
	for _, p := range codex {
		models, _ := p.Val("availableModels").([]any)
		next := withCodexCatalog(models, cat)
		if next == nil {
			continue
		}
		id, _ := p.Val("id").(string)
		row, err := s.storeAvailable(ctx, db, id, validModels(next))
		if err != nil {
			log.Printf("[ACP] Could not backfill Fast from the Codex catalog: %v", err)
			continue
		}
		if row != nil {
			done = append(done, id)
			log.Printf("[ACP] Fast from the Codex catalog for provider %s", id)
		}
	}
	return done
}
