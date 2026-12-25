package main

import (
	"context"
	"errors"
	"testing"
)

func TestRunRemoteACPStdio(t *testing.T) {
	if code := runRemoteACPStdio(func(context.Context) error { return nil }); code != 0 {
		t.Fatalf("success exit code = %d, want 0", code)
	}
	if code := runRemoteACPStdio(func(context.Context) error { return errors.New("boom") }); code != 1 {
		t.Fatalf("error exit code = %d, want 1", code)
	}
}
