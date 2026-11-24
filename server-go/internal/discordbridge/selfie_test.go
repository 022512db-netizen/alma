package discordbridge

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSelfiePrompt(t *testing.T) {
	for text, want := range map[string]string{
		"[From: 裸体] nsfw selfie": selfieDefault, // the [From:] tag is not read
		"[msg:1] 来张全裸 nsfw 自拍":   selfieKeywords[0].prompt,
		"nsfw 自拍 裸":              selfieKeywords[1].prompt,
		"nsfw 自拍 内衣 性感":          selfieKeywords[2].prompt,
		"nsfw 自拍 性感":             selfieKeywords[3].prompt,
		"selfie NSFW please":     selfieDefault,
	} {
		if got := selfiePrompt(text); got != want {
			t.Errorf("selfiePrompt(%q) = %q, want %q", text, got, want)
		}
	}
}

// The owner's DM: the first path line `alma selfie local` prints, if the
// file is there; a failed run or a missing file leaves the turn to run.
func TestSelfiePath(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "selfie.png")
	os.WriteFile(img, []byte("png"), 0o644)
	args := filepath.Join(dir, "args")
	bin := filepath.Join(dir, "alma")
	os.WriteFile(bin, []byte("#!/bin/sh\necho \"$*\" > "+args+"\necho generating\necho \"  "+img+"  \"\necho /other.png\n"), 0o755)
	if got := selfiePath(context.Background(), bin, "a prompt"); got != img {
		t.Fatalf("selfiePath = %q", got)
	}
	if a, _ := os.ReadFile(args); strings.TrimSpace(string(a)) != "selfie local a prompt" {
		t.Errorf("args %q", a)
	}
	os.Remove(img)
	if got := selfiePath(context.Background(), bin, "a prompt"); got != "" {
		t.Errorf("a missing file: %q", got)
	}
	fail := filepath.Join(dir, "fail")
	os.WriteFile(fail, []byte("#!/bin/sh\necho "+img+"\nexit 1\n"), 0o755)
	os.WriteFile(img, []byte("png"), 0o644)
	if got := selfiePath(context.Background(), fail, "p"); got != "" {
		t.Errorf("a failed run: %q", got)
	}
}

func TestSelfieOwner(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if isOwner("901") {
		t.Error("an owner with no USER.md")
	}
	os.MkdirAll(filepath.Join(home, ".config", "alma"), 0o755)
	os.WriteFile(filepath.Join(home, ".config", "alma", "USER.md"), []byte("---\nname: Owner\ndiscord_id: \"901\"\n---\n"), 0o644)
	if !isOwner("901") || isOwner("902") || isOwner("") {
		t.Error("isOwner")
	}
}
