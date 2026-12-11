package httpx

import (
	"context"
	"errors"
)

// G349: a deferral can say why Go left the request to Node. The why is a
// fixed phrase from the code (never user data, never an error's text): it
// goes into the Node wake reason the app sends as telemetry.

// Deferral is ErrDefer with its why.
type Deferral struct{ Why string }

func (d *Deferral) Error() string { return ErrDefer.Error() + ": " + d.Why }
func (d *Deferral) Unwrap() error { return ErrDefer }

// DeferBecause is ErrDefer saying why; "" is plain ErrDefer.
func DeferBecause(why string) error {
	if why == "" {
		return ErrDefer
	}
	return &Deferral{Why: why}
}

// DeferWhy is err's why ("" when it gives none).
func DeferWhy(err error) string {
	var d *Deferral
	if errors.As(err, &d) {
		return d.Why
	}
	// A package's own deferral type with a fixed why (threadshttp's).
	var w interface{ DeferWhy() string }
	if errors.As(err, &w) {
		return w.DeferWhy()
	}
	return ""
}

type deferWhyKey struct{}

// WithDeferWhy carries a deferral's why with the request handed to Node.
func WithDeferWhy(ctx context.Context, why string) context.Context {
	if why == "" {
		return ctx
	}
	return context.WithValue(ctx, deferWhyKey{}, why)
}

// DeferWhyOf is the why WithDeferWhy put in ctx.
func DeferWhyOf(ctx context.Context) string {
	s, _ := ctx.Value(deferWhyKey{}).(string)
	return s
}
