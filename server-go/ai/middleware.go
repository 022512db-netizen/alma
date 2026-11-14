package ai

import (
	"context"
	"regexp"

	"github.com/yetone/alma/server-go/ai/provider"
)

// MiddlewareCallType is "generate" or "stream".
type MiddlewareCallType string

// LanguageModelMiddleware mirrors LanguageModelV4Middleware. Nil fields are
// pass-throughs.
type LanguageModelMiddleware struct {
	TransformParams func(ctx context.Context, typ MiddlewareCallType, params provider.CallOptions, model provider.LanguageModel) (provider.CallOptions, error)
	WrapGenerate    func(ctx context.Context, w WrapCall) (*provider.GenerateResult, error)
	WrapStream      func(ctx context.Context, w WrapCall) (*provider.StreamResult, error)

	OverrideProvider      func(model provider.LanguageModel) string
	OverrideModelID       func(model provider.LanguageModel) string
	OverrideSupportedURLs func(model provider.LanguageModel) map[string][]*regexp.Regexp
}

// WrapCall is passed to WrapGenerate / WrapStream.
type WrapCall struct {
	DoGenerate func() (*provider.GenerateResult, error)
	DoStream   func() (*provider.StreamResult, error)
	Params     provider.CallOptions
	Model      provider.LanguageModel
}

// WrapLanguageModelOptions are the wrapLanguageModel options.
type WrapLanguageModelOptions struct {
	Model      provider.LanguageModel
	Middleware []LanguageModelMiddleware
	ModelID    string
	ProviderID string
}

// WrapLanguageModel mirrors wrapLanguageModel: the first middleware is the
// outermost.
func WrapLanguageModel(o WrapLanguageModelOptions) provider.LanguageModel {
	m := o.Model
	for i := len(o.Middleware) - 1; i >= 0; i-- {
		m = &wrappedModel{inner: m, mw: o.Middleware[i], modelID: o.ModelID, providerID: o.ProviderID}
	}
	return m
}

type wrappedModel struct {
	inner      provider.LanguageModel
	mw         LanguageModelMiddleware
	modelID    string
	providerID string
}

func (w *wrappedModel) Provider() string {
	if w.providerID != "" {
		return w.providerID
	}
	if w.mw.OverrideProvider != nil {
		return w.mw.OverrideProvider(w.inner)
	}
	return w.inner.Provider()
}

func (w *wrappedModel) ModelID() string {
	if w.modelID != "" {
		return w.modelID
	}
	if w.mw.OverrideModelID != nil {
		return w.mw.OverrideModelID(w.inner)
	}
	return w.inner.ModelID()
}

func (w *wrappedModel) SupportedURLs(ctx context.Context) map[string][]*regexp.Regexp {
	if w.mw.OverrideSupportedURLs != nil {
		if u := w.mw.OverrideSupportedURLs(w.inner); u != nil {
			return u
		}
	}
	return w.inner.SupportedURLs(ctx)
}

func (w *wrappedModel) call(ctx context.Context, typ MiddlewareCallType, params provider.CallOptions) (WrapCall, error) {
	if w.mw.TransformParams != nil {
		p, err := w.mw.TransformParams(ctx, typ, params, w.inner)
		if err != nil {
			return WrapCall{}, err
		}
		params = p
	}
	return WrapCall{
		DoGenerate: func() (*provider.GenerateResult, error) { return w.inner.DoGenerate(ctx, params) },
		DoStream:   func() (*provider.StreamResult, error) { return w.inner.DoStream(ctx, params) },
		Params:     params,
		Model:      w.inner,
	}, nil
}

func (w *wrappedModel) DoGenerate(ctx context.Context, params provider.CallOptions) (*provider.GenerateResult, error) {
	c, err := w.call(ctx, "generate", params)
	if err != nil {
		return nil, err
	}
	if w.mw.WrapGenerate != nil {
		return w.mw.WrapGenerate(ctx, c)
	}
	return c.DoGenerate()
}

func (w *wrappedModel) DoStream(ctx context.Context, params provider.CallOptions) (*provider.StreamResult, error) {
	c, err := w.call(ctx, "stream", params)
	if err != nil {
		return nil, err
	}
	if w.mw.WrapStream != nil {
		return w.mw.WrapStream(ctx, c)
	}
	return c.DoStream()
}
