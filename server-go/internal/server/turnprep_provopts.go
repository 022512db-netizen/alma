package server

import (
	"context"
	"database/sql"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/threadshttp"
	"github.com/yetone/alma/server-go/internal/turnprep"
)

// turnProviderOptsInputs (G7 (d) step 1) is prepareTurnRequest's
// turnProviderOptionsRequest for a database provider, in Node's key order:
// the provider block Go built, the stored model's capabilities and levels,
// the send's, the thread's and the project's effort, the auto-compact
// inputs, the Gemini image aspect ratio and the user's providerOptions.
func (s *Server) turnProviderOptsInputs(ctx context.Context, db *sql.DB, threadID, providerID, modelID string,
	h, thread, provider *jsonx.Object, providerWhy string, compact *turnprep.Compact) (*jsonx.Object, string) {
	switch {
	case providerWhy != "":
		return nil, providerWhy
	case provider == nil:
		return nil, "no provider block"
	case thread == nil:
		return nil, "no thread row"
	case compact == nil || compact.SettingsWhy != "":
		return nil, "auto compact settings not built"
	}
	block, ok := jsonx.AsObject(provider.Val("provider"))
	if !ok {
		return nil, "no provider block"
	}
	row, err := providers.ByID(ctx, db, providerID)
	if err != nil {
		return nil, "provider row: " + err.Error()
	}
	if row == nil {
		return nil, "no provider row (a plugin or built-in provider)"
	}
	reqV, has := h.Get("reasoningEffort")
	if !has {
		return nil, "no reasoningEffort in the history section"
	}
	if !nullOrString(reqV) || !nullOrString(provider.Val("threadEffort")) {
		return nil, "an effort that is not a string"
	}
	reasons, why := s.modelCap(ctx, row, modelID, "reasoning")
	if why != "" {
		return nil, why
	}
	img, why := s.modelCap(ctx, row, modelID, "imageOutput")
	if why != "" {
		return nil, why
	}
	projectDefault := any(nil)
	if ws, _ := thread.Val("workspaceId").(string); ws != "" {
		_, e, err := threadshttp.ProjectRunDefaults(db, ws)
		if err != nil {
			return nil, "project defaults: " + err.Error()
		}
		if e != "" {
			projectDefault = e
		}
	}
	levels, ok := storedReasoningLevels(row, modelID)
	if !ok {
		return nil, "reasoning levels that are not strings"
	}
	enabled := compact.Settings.Val("enabled") == true
	threshold, _ := compact.Settings.Val("threshold").(float64)
	if threshold == 0 {
		threshold = 80 // `threshold || 80`
	}
	window, limit := any(nil), any(nil)
	if enabled {
		if compact.WindowWhy != "" || compact.OutputWhy != "" {
			return nil, "context window: " + compact.WindowWhy + compact.OutputWhy
		}
		if compact.Window != nil {
			window = *compact.Window
		}
		if compact.OutputLimit != nil {
			limit = *compact.OutputLimit
		}
	}
	aspect := any("")
	if row.Val("type") == "google" && img {
		aspect = imageGenAspectRatio(ctx, db)
	}
	user := any(nil)
	if models, ok := row.Val("availableModels").([]any); ok {
		for _, m := range models {
			if mo, ok := jsonx.AsObject(m); ok && mo.Val("id") == modelID {
				user = mo.Val("providerOptions")
				break
			}
		}
	}

	r := jsonx.NewObject()
	r.Set("requested", reqV)
	r.Set("threadEffort", provider.Val("threadEffort"))
	r.Set("projectDefault", projectDefault)
	if levels != nil {
		r.Set("levels", stringsToAny(levels))
	} else {
		r.Set("levels", nil)
	}
	a := jsonx.NewObject()
	a.Set("enabled", enabled)
	a.Set("thresholdPercent", threshold)
	a.Set("contextWindow", window)
	a.Set("maxOutputTokens", limit)
	out := jsonx.NewObject()
	out.Set("threadId", threadID)
	out.Set("providerId", providerID)
	out.Set("modelId", modelID)
	out.Set("isPluginProvider", false)
	out.Set("pluginSdkType", nil)
	out.Set("pluginUsesResponsesAPI", false)
	out.Set("provider", block)
	out.Set("modelSupportsReasoning", reasons)
	out.Set("modelSupportsImageOutput", img)
	out.Set("reasoning", r)
	out.Set("autoCompact", a)
	out.Set("imageAspectRatio", aspect)
	out.Set("userProviderOptions", user)
	return out, ""
}

func nullOrString(v any) bool {
	switch v.(type) {
	case nil, string:
		return true
	}
	return false
}

func stringsToAny(s []string) []any {
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

// imageGenAspectRatio is `JSON.parse(settingsData)?.imageGen?.aspectRatio
// || ”` (an unreadable row reads ”).
func imageGenAspectRatio(ctx context.Context, db *sql.DB) any {
	var raw string
	if err := db.QueryRowContext(ctx, `SELECT settings_data FROM app_settings WHERE id = 'default'`).Scan(&raw); err != nil {
		return ""
	}
	v, err := jsonx.Parse([]byte(raw))
	if err != nil {
		return ""
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return ""
	}
	ig, _ := jsonx.AsObject(o.Val("imageGen"))
	if ig == nil {
		return ""
	}
	if ar := ig.Val("aspectRatio"); jsonx.Truthy(ar) {
		return ar
	}
	return ""
}
