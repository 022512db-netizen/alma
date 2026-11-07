package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGb1PostHogEnv(t *testing.T) {
	repo := t.TempDir()
	t.Setenv("VITE_PUBLIC_POSTHOG_KEY", "")
	t.Setenv("VITE_PUBLIC_POSTHOG_HOST", "")
	t.Setenv("MYGO_LDFLAGS", "")
	p := &packer{repo: repo}
	if env := p.gb1PostHogEnv(); env != nil {
		t.Fatalf("no key: %v", env)
	}
	// .env files, later ones winning, as Vite's loadEnv in production.
	_ = os.WriteFile(filepath.Join(repo, ".env"), []byte("VITE_PUBLIC_POSTHOG_KEY=phc_base\n# c\nVITE_PUBLIC_POSTHOG_HOST=\"https://eu.i.posthog.com\"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, ".env.production.local"), []byte("export VITE_PUBLIC_POSTHOG_KEY=phc_prod # local\n"), 0o644)
	env := p.gb1PostHogEnv()
	want := "MYGO_LDFLAGS=-X " + gb1AppPkg + ".gb1PHKey=phc_prod -X " + gb1AppPkg + ".gb1PHHost=https://eu.i.posthog.com"
	if len(env) != 1 || env[0] != want {
		t.Fatalf("%v\nwant %s", env, want)
	}
	// The environment wins; existing MYGO_LDFLAGS are kept.
	t.Setenv("VITE_PUBLIC_POSTHOG_KEY", "phc_env")
	t.Setenv("MYGO_LDFLAGS", "-s")
	env = p.gb1PostHogEnv()
	if len(env) != 1 || !strings.HasPrefix(env[0], "MYGO_LDFLAGS=-s -X ") || !strings.Contains(env[0], ".gb1PHKey=phc_env ") {
		t.Fatal(env)
	}
	// A value that would break the flag string is refused.
	t.Setenv("VITE_PUBLIC_POSTHOG_KEY", "phc bad")
	if env := p.gb1PostHogEnv(); env != nil {
		t.Fatal(env)
	}
}

func TestGb1RequireKey(t *testing.T) {
	t.Setenv("VITE_PUBLIC_POSTHOG_KEY", "")
	t.Setenv("VITE_PUBLIC_POSTHOG_HOST", "")
	t.Setenv("MYGO_LDFLAGS", "")
	p := &packer{repo: t.TempDir()}
	if err := p.gb1RequireKey(); err != nil {
		t.Fatalf("dev build must not need a key: %v", err)
	}
	p.x4.requireSigning = true
	if err := p.gb1RequireKey(); err == nil {
		t.Fatal("-require-signing release without a key passed")
	}
	p.x4.requireSigning, p.x4.requireAnalytics = false, true
	if err := p.gb1RequireKey(); err == nil {
		t.Fatal("-require-analytics without a key passed")
	}
	t.Setenv("VITE_PUBLIC_POSTHOG_KEY", "phc_gb1fixture")
	if err := p.gb1RequireKey(); err != nil {
		t.Fatalf("key set: %v", err)
	}
}
