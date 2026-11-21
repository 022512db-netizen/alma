package fileicon

import "testing"

func TestName(t *testing.T) {
	for file, want := range map[string]string{
		"/x/output-language-own-setting.md": "markdown",
		"commitMessagePrompt.test.ts":       "test-ts",
		"commitMessagePrompt.ts":            "typescript",
		"index.d.ts":                        "typescript-def",
		"App.tsx":                           "react-ts",
		"README.md":                         "readme",
		"LICENSE":                           "license",
		"Dockerfile":                        "docker",
		"docker-compose.yml":                "docker",
		"package.json":                      "nodejs",
		"pnpm-lock.yaml":                    "pnpm",
		"go.mod":                            "go-mod",
		"main_test.go":                      "go",
		"tsconfig.node.json":                "tsconfig",
		".env.local":                        "tune",
		"CLAUDE.md":                         "claude",
		"notes.TXT":                         "document",
		"report.PDF":                        "pdf",
		"shot.png":                          "image",
		"data.jsonl":                        "json",
		"archive.tar.gz":                    "zip",
		"run.sh":                            "console",
		"mystery.qqq":                       "document",
		"Makefile":                          "makefile",
	} {
		if got := Name(file); got != want {
			t.Errorf("Name(%q) = %q, want %q", file, got, want)
		}
	}
}

// Every icon the maps name is there and parses.
func TestEveryIconParses(t *testing.T) {
	names := map[string]bool{"document": true}
	for _, v := range byName {
		names[v] = true
	}
	for _, v := range byExt {
		names[v] = true
	}
	for _, s := range byPrefix {
		names[s[1]] = true
	}
	for _, s := range bySuffix {
		names[s[1]] = true
	}
	for n := range names {
		if _, ok := svgs[n]; !ok {
			t.Errorf("no icon %q", n)
			continue
		}
		if s := ByName(n); s == nil {
			t.Errorf("icon %q does not parse", n)
		} else if w, h := s.Size(); w <= 0 || h <= 0 {
			t.Errorf("icon %q is %vx%v", n, w, h)
		}
	}
}
