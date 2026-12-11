package turns

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// Made-up values only.
func g332Secrets() []nodebridge.TurnSecret {
	return []nodebridge.TurnSecret{
		{Name: "GH_TOKEN", Value: "gh-made-up-1", Env: true},
		{Name: "NOENV_TOKEN", Value: "plain-made-up-2", Env: false},
		{Name: "CI", Value: "ci-made-up-3", Env: true},
		{Name: "SHORT", Value: "abc", Env: true},
	}
}

func TestG332SpawnSecrets(t *testing.T) {
	cfg := &nodebridge.TurnNativeBash{Shell: "/bin/bash", ShellArgs: []string{"-c"}, Env: map[string]string{"CI": "1", "HOME": "/h"}, ScratchDir: t.TempDir(), Secrets: g332Secrets()}
	sp := newBashSpawn(cfg, cfg.ScratchDir, "true", map[string]string{"ALMA_THREAD_ID": "t"})
	for _, want := range []string{"GH_TOKEN=gh-made-up-1", "CI=1", "SHORT=abc", "ALMA_THREAD_ID=t"} {
		if !slices.Contains(sp.env, want) {
			t.Errorf("env lacks %s: %v", want, sp.env)
		}
	}
	for _, e := range sp.env {
		if strings.HasPrefix(e, "NOENV_TOKEN=") || e == "CI=ci-made-up-3" {
			t.Errorf("env has %s", e)
		}
	}
	if sp.redact == nil || sp.redact("x gh-made-up-1 y") != "x [REDACTED:GH_TOKEN] y" {
		t.Fatal("no redaction")
	}
	cfg.Secrets = nil
	if sp := newBashSpawn(cfg, cfg.ScratchDir, "true", nil); sp.redact != nil {
		t.Fatal("redaction with no secrets")
	}
}

func TestG332Redact(t *testing.T) {
	smile := string(rune(0x1F600))
	pi := string(rune(0x3c0))
	vals := append(g332Secrets(),
		nodebridge.TurnSecret{Name: "ASTRAL", Value: smile + smile + smile}, // 6 UTF-16 units
		nodebridge.TurnSecret{Name: "PI", Value: strings.Repeat(pi, 5)},     // 5
		nodebridge.TurnSecret{Name: "LONGER", Value: "gh-made-up-1-and-more"},
	)
	for in, want := range map[string]string{
		"":                                 "",
		"no secrets here abc":              "no secrets here abc",
		"a=gh-made-up-1;b=gh-made-up-1":    "a=[REDACTED:GH_TOKEN];b=[REDACTED:GH_TOKEN]",
		"plain-made-up-2 and ci-made-up-3": "[REDACTED:NOENV_TOKEN] and [REDACTED:CI]",
		smile + smile + smile + "!":        "[REDACTED:ASTRAL]!",
		strings.Repeat(pi, 5):              strings.Repeat(pi, 5),
		"gh-made-up-1-and-more":            "[REDACTED:GH_TOKEN]-and-more", // table order, as Node's loop
	} {
		if got := redactStoredSecrets(vals, in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
