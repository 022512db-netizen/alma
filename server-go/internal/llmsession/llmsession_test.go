package llmsession

import (
	"context"
	"testing"
)

func TestWithFrom(t *testing.T) {
	ctx := context.Background()
	if got := From(ctx); got != "" {
		t.Fatalf("bare context names %q", got)
	}
	if got := From(With(ctx, "")); got != "" {
		t.Fatalf("empty thread names %q", got)
	}
	inner := With(With(ctx, "a"), "b")
	if got := From(inner); got != "b" {
		t.Fatalf("inner session %q", got)
	}
}
