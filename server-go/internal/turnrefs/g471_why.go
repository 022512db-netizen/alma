package turnrefs

// G471: "given back: prompt refs not answered in Go" said nothing of why
// the block went to Node. A give-back now carries a fixed phrase — the
// reference kind Go has no card for ("ref kind skill"), the card that
// failed ("thread card"), or the request's shape — never a URI, a title
// or an error's text.

import (
	"errors"
	"slices"
	"strings"

	"github.com/yetone/alma/server-go/internal/refs"
)

// whyErr is errNode with a fixed phrase.
type whyErr struct{ why string }

func (e *whyErr) Error() string { return errNode.Error() + ": " + e.why }
func (e *whyErr) Unwrap() error { return errNode }

func leave(why string) error { return &whyErr{why} }

// WhyOf is err's fixed phrase, "" when it has none.
func WhyOf(err error) string {
	var w *whyErr
	if errors.As(err, &w) {
		return w.why
	}
	return ""
}

// cardWhy names a card's failure by its kind when it said nothing itself.
func cardWhy(kind string, err error) error {
	if WhyOf(err) != "" {
		return err
	}
	return &whyErr{kind + " card"}
}

// Fallback is the {"fallback": …} reason of a give-back.
func Fallback(err error) string {
	if w := WhyOf(err); w != "" {
		return errNode.Error() + ": " + w
	}
	return errNode.Error()
}

// FallbackWhy is the fixed phrase of a Fallback reason, "" for any other
// text.
func FallbackWhy(reason string) string {
	w, ok := strings.CutPrefix(reason, errNode.Error()+": ")
	if !ok || !IsWhy(w) {
		return ""
	}
	return w
}

// IsWhy: a phrase this package writes.
func IsWhy(w string) bool {
	switch w {
	case "message text unreadable", "database", "project pins", "invalid UTF-8",
		"request shape", "lone surrogate", "no database",
		"thread card", "message card", "snippet card":
		return true
	}
	if k, ok := strings.CutPrefix(w, "ref kind "); ok {
		return slices.Contains(refs.Kinds, k)
	}
	return false
}
