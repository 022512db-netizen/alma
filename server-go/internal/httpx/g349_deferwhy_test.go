package httpx

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestG349DeferWhy(t *testing.T) {
	err := DeferBecause("no DB")
	if !errors.Is(err, ErrDefer) || DeferWhy(err) != "no DB" || err.Error() != ErrDefer.Error()+": no DB" {
		t.Fatal(err)
	}
	if w := fmt.Errorf("wrapped: %w", err); !errors.Is(w, ErrDefer) || DeferWhy(w) != "no DB" {
		t.Fatal(w)
	}
	if DeferBecause("") != ErrDefer || DeferWhy(ErrDefer) != "" || DeferWhy(nil) != "" {
		t.Fatal("plain ErrDefer")
	}
	ctx := WithDeferWhy(context.Background(), "query shape")
	if DeferWhyOf(ctx) != "query shape" || DeferWhyOf(context.Background()) != "" {
		t.Fatal(DeferWhyOf(ctx))
	}
	if WithDeferWhy(ctx, "") != ctx {
		t.Fatal("empty why adds nothing")
	}
}
