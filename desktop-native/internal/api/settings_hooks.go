package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
)

// The Hooks settings endpoints (src/services/hooksApiClient.ts).

// HKCommand is HookCommandConfig.
type HKCommand struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout *int   `json:"timeout,omitempty"`
	Enabled *bool  `json:"enabled,omitempty"`
}

// HKRule is HookRuleConfig.
type HKRule struct {
	Matcher *string     `json:"matcher,omitempty"`
	Hooks   []HKCommand `json:"hooks"`
}

// HKConfig is HooksConfig: hooks keyed by event, kept in the file's order
// (the renderer lists Object.keys in insertion order).
type HKConfig struct {
	Events []string
	Rules  map[string][]HKRule
}

// Clone deep-copies the config, for an editable local copy.
func (h HKConfig) Clone() HKConfig {
	out := HKConfig{Events: append([]string(nil), h.Events...), Rules: map[string][]HKRule{}}
	for k, rules := range h.Rules {
		rs := make([]HKRule, len(rules))
		for i, r := range rules {
			rs[i] = HKRule{Hooks: append([]HKCommand(nil), r.Hooks...)}
			if r.Matcher != nil {
				m := *r.Matcher
				rs[i].Matcher = &m
			}
		}
		out.Rules[k] = rs
	}
	return out
}

// MarshalJSON writes {"hooks": {...}} in Events order.
func (h HKConfig) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(`{"hooks":{`)
	for i, ev := range h.Events {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(ev)
		b.Write(k)
		b.WriteByte(':')
		rules := h.Rules[ev]
		if rules == nil {
			rules = []HKRule{}
		}
		for j := range rules {
			if rules[j].Hooks == nil {
				rules[j].Hooks = []HKCommand{}
			}
		}
		v, err := json.Marshal(rules)
		if err != nil {
			return nil, err
		}
		b.Write(v)
	}
	b.WriteString(`}}`)
	return b.Bytes(), nil
}

// UnmarshalJSON reads {"hooks": {...}}, keeping the key order.
func (h *HKConfig) UnmarshalJSON(data []byte) error {
	var outer struct {
		Hooks json.RawMessage `json:"hooks"`
	}
	if err := json.Unmarshal(data, &outer); err != nil {
		return err
	}
	h.Events, h.Rules = nil, map[string][]HKRule{}
	if len(outer.Hooks) == 0 || string(outer.Hooks) == "null" {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(outer.Hooks))
	if _, err := dec.Token(); err != nil { // {
		return err
	}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := t.(string)
		var rules []HKRule
		if err := dec.Decode(&rules); err != nil {
			return err
		}
		if _, dup := h.Rules[key]; !dup {
			h.Events = append(h.Events, key)
		}
		h.Rules[key] = rules
	}
	return nil
}

// HKGet is GET /api/hooks: the config and its file's path.
func (c *Client) HKGet(ctx context.Context) (HKConfig, string, error) {
	var out struct {
		Config     HKConfig `json:"config"`
		ConfigPath string   `json:"configPath"`
	}
	err := c.do(ctx, http.MethodGet, "/api/hooks", nil, &out)
	return out.Config, out.ConfigPath, err
}

// HKPut is PUT /api/hooks {config}.
func (c *Client) HKPut(ctx context.Context, cfg HKConfig) (HKConfig, error) {
	var out struct {
		Config HKConfig `json:"config"`
	}
	err := c.do(ctx, http.MethodPut, "/api/hooks", map[string]any{"config": cfg}, &out)
	return out.Config, err
}

// HKReload is POST /api/hooks/reload: re-read the file.
func (c *Client) HKReload(ctx context.Context) (HKConfig, error) {
	var out struct {
		Config HKConfig `json:"config"`
	}
	err := c.do(ctx, http.MethodPost, "/api/hooks/reload", nil, &out)
	return out.Config, err
}

// HKPath is GET /api/hooks/path.
func (c *Client) HKPath(ctx context.Context) (string, error) {
	var out struct {
		Path string `json:"path"`
	}
	err := c.do(ctx, http.MethodGet, "/api/hooks/path", nil, &out)
	return out.Path, err
}
