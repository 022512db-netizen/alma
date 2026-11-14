package acpsession

import (
	"context"
	"errors"
	"log"
	"sync"
)

// acp-session-model.ts: apply the model picked in Alma to a live ACP
// session — the advertised "model" config option (session/set_config_option)
// first, the legacy session/set_model only for agents that still advertise a
// models block — and re-apply the pinned model whenever a new session opens.

// SelectValue is one option (or option group) of a select config option.
type SelectValue struct {
	Value   any           `json:"value,omitempty"`
	Options []SelectValue `json:"options,omitempty"`
}

// ConfigOption is a session config option as session/new reports it.
type ConfigOption struct {
	ID           any           `json:"id,omitempty"`
	Name         any           `json:"name,omitempty"`
	Category     any           `json:"category,omitempty"`
	Type         any           `json:"type,omitempty"`
	CurrentValue any           `json:"currentValue,omitempty"`
	Options      []SelectValue `json:"options,omitempty"`
}

// LegacyModels is session/new's unstable models block.
type LegacyModels struct {
	CurrentModelID  string `json:"currentModelId,omitempty"`
	AvailableModels []struct {
		ModelID string `json:"modelId,omitempty"`
	} `json:"availableModels,omitempty"`
}

// SessionResponse is the parts of session/new's answer used here.
type SessionResponse struct {
	SessionID     string         `json:"sessionId,omitempty"`
	Models        *LegacyModels  `json:"models,omitempty"`
	ConfigOptions []ConfigOption `json:"configOptions,omitempty"`
}

// ModelTarget is the live session a model is applied to (ACPLanguageModel).
type ModelTarget interface {
	SessionID() string
	SessionResponse() *SessionResponse
	CurrentModelID() string
	SetCurrentModelID(string)
	// SetSessionConfigOption sends session/set_config_option; the answer's
	// configOptions, nil when it carried none. ErrNoConnection when there is
	// no live connection.
	SetSessionConfigOption(ctx context.Context, sessionID, configID, value string) ([]ConfigOption, error)
	// SetModel sends session/set_model.
	SetModel(ctx context.Context, modelID string) error
}

// ErrNoConnection is applyAcpSessionModel's "no live session connection".
var ErrNoConnection = errors.New("ACP session/set_config_option unavailable: no live session connection")

// ApplyMethod is AcpModelApplyMethod.
type ApplyMethod string

const (
	AppliedConfigOption ApplyMethod = "config_option"
	AppliedSetModel     ApplyMethod = "set_model"
	ApplySkipped        ApplyMethod = "skipped"
)

func isSelect(o *ConfigOption) bool {
	_, isStr := o.ID.(string)
	return isStr && (o.Type == nil || o.Type == "select")
}

// FindModelConfigOption is findModelConfigOption: category "model" first,
// then id "model".
func FindModelConfigOption(r *SessionResponse) *ConfigOption {
	if r == nil {
		return nil
	}
	for i := range r.ConfigOptions {
		if o := &r.ConfigOptions[i]; isSelect(o) && o.Category == "model" {
			return o
		}
	}
	for i := range r.ConfigOptions {
		if o := &r.ConfigOptions[i]; isSelect(o) && o.ID == "model" {
			return o
		}
	}
	return nil
}

func optionValues(o *ConfigOption) []string {
	var out []string
	for _, v := range o.Options {
		items := []SelectValue{v}
		if v.Options != nil {
			items = v.Options
		}
		for _, it := range items {
			if s, ok := it.Value.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// UsesModelConfigOption is usesModelConfigOption.
func UsesModelConfigOption(m ModelTarget) bool {
	return FindModelConfigOption(m.SessionResponse()) != nil
}

// CurrentModel is getAcpCurrentModel.
func CurrentModel(m ModelTarget) string {
	r := m.SessionResponse()
	if o := FindModelConfigOption(r); o != nil {
		if s, ok := o.CurrentValue.(string); ok {
			return s
		}
	}
	if r != nil && r.Models != nil && r.Models.CurrentModelID != "" {
		return r.Models.CurrentModelID
	}
	return m.CurrentModelID()
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// ApplySessionModel is applyAcpSessionModel. "default" is only sent when the
// agent lists a "default" option of its own.
func ApplySessionModel(ctx context.Context, m ModelTarget, modelID string) (ApplyMethod, error) {
	r := m.SessionResponse()
	if o := FindModelConfigOption(r); o != nil {
		if modelID == "default" && !contains(optionValues(o), "default") {
			return ApplySkipped, nil
		}
		sid := m.SessionID()
		if sid == "" {
			return "", ErrNoConnection
		}
		opts, err := m.SetSessionConfigOption(ctx, sid, o.ID.(string), modelID)
		if err != nil {
			return "", err
		}
		if opts != nil {
			r.ConfigOptions = opts
		} else {
			o.CurrentValue = modelID
		}
		if cur := CurrentModel(m); cur != "" {
			m.SetCurrentModelID(cur)
		} else {
			m.SetCurrentModelID(modelID)
		}
		return AppliedConfigOption, nil
	}
	if modelID == "default" {
		listed := false
		if r != nil && r.Models != nil {
			for _, am := range r.Models.AvailableModels {
				listed = listed || am.ModelID == "default"
			}
		}
		if !listed {
			return ApplySkipped, nil
		}
	}
	if err := m.SetModel(ctx, modelID); err != nil {
		return "", err
	}
	return AppliedSetModel, nil
}

// ModelPin is syncAcpSessionModel's pin: the model a language model keeps
// across the sessions its provider opens.
type ModelPin struct {
	mu        sync.Mutex
	modelID   string
	appliedID string
}

// Sync is syncAcpSessionModel: pin modelID and apply it now. The session is
// marked applied even when the agent rejects it — retrying on every prompt
// cannot succeed.
func (p *ModelPin) Sync(ctx context.Context, m ModelTarget, modelID string) (ApplyMethod, error) {
	p.mu.Lock()
	p.modelID = modelID
	p.mu.Unlock()
	method, err := ApplySessionModel(ctx, m, modelID)
	p.mu.Lock()
	p.appliedID = m.SessionID()
	p.mu.Unlock()
	return method, err
}

// AfterStartSession is the startSession hook: a session opened since the
// last apply gets the pinned model before its first prompt.
func (p *ModelPin) AfterStartSession(ctx context.Context, m ModelTarget) {
	p.mu.Lock()
	pinned, applied := p.modelID, p.appliedID
	p.mu.Unlock()
	sid := m.SessionID()
	if pinned == "" || sid == "" || sid == applied {
		return
	}
	if !UsesModelConfigOption(m) && m.CurrentModelID() == pinned {
		p.mu.Lock()
		p.appliedID = sid
		p.mu.Unlock()
		return
	}
	if _, err := ApplySessionModel(ctx, m, pinned); err != nil {
		log.Printf("[ACP] Could not re-apply model %q to new session %s: %v", pinned, sid, err)
		return
	}
	p.mu.Lock()
	p.appliedID = sid
	p.mu.Unlock()
}
