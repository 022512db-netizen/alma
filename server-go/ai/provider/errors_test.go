package provider

import (
	"errors"
	"testing"
)

func TestGetErrorMessageRendered(t *testing.T) {
	for _, c := range []struct {
		err  any
		want string
	}{
		{errors.New("ENOENT: x"), "Error: ENOENT: x"},
		// A ZodError thrown in Node: its toString is the bare message.
		{&RenderedError{Message: "[]", Rendered: "[]"}, "[]"},
		{&TypeValidationError{Value: 1, Cause: &RenderedError{Message: "[]", Rendered: "[]"}}, "AI_TypeValidationError: Type validation failed: Value: 1.\nError message: []"},
	} {
		if got := GetErrorMessage(c.err); got != c.want {
			t.Errorf("GetErrorMessage(%v) = %q, want %q", c.err, got, c.want)
		}
	}
}
