package main

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// gb1AppPkg holds the PostHog key and host the app links in
// (internal/app/gb1_posthog.go).
const gb1AppPkg = "github.com/yetone/alma/desktop-native/internal/app"

// gb1RequireKey fails up front, before anything is built, when a release
// build (-require-analytics, or -require-signing, which every release
// passes) has no usable PostHog key: such a build would silently send no
// analytics, unlike origin's release, which links the alma-releases
// VITE_PUBLIC_POSTHOG_KEY/HOST secrets into the renderer.
func (p *packer) gb1RequireKey() error {
	if !p.x4.requireAnalytics && !p.x4.requireSigning {
		return nil
	}
	if p.gb1PostHogEnv() == nil {
		return errors.New("release build without analytics: set VITE_PUBLIC_POSTHOG_KEY (and VITE_PUBLIC_POSTHOG_HOST), as alma-releases passes them to the Electron build from its secrets")
	}
	return nil
}

// gb1PostHogEnv is the MYGO_LDFLAGS entry that links the PostHog key and
// host into the app, read as origin's Vite build reads them:
// VITE_PUBLIC_POSTHOG_KEY / VITE_PUBLIC_POSTHOG_HOST from the environment,
// else the repo's .env files (Vite's production order). No key: none, and
// the app sends no analytics.
func (p *packer) gb1PostHogEnv() []string {
	vars := gb1DotEnv(p.repo)
	get := func(k string) string {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
		return vars[k]
	}
	key, host := get("VITE_PUBLIC_POSTHOG_KEY"), get("VITE_PUBLIC_POSTHOG_HOST")
	if key == "" || strings.ContainsAny(key+host, " \t'\"") {
		logf("PostHog: no VITE_PUBLIC_POSTHOG_KEY, analytics off in this build")
		return nil
	}
	flags := "-X " + gb1AppPkg + ".gb1PHKey=" + key
	if host != "" {
		flags += " -X " + gb1AppPkg + ".gb1PHHost=" + host
	}
	if old := strings.TrimSpace(os.Getenv("MYGO_LDFLAGS")); old != "" {
		flags = old + " " + flags
	}
	logf("PostHog: analytics key linked in")
	return []string{"MYGO_LDFLAGS=" + flags}
}

// gb1DotEnv reads repo/.env, .env.local, .env.production,
// .env.production.local, later files winning (Vite's loadEnv).
func gb1DotEnv(repo string) map[string]string {
	out := map[string]string{}
	if repo == "" {
		return out
	}
	for _, name := range []string{".env", ".env.local", ".env.production", ".env.production.local"} {
		f, err := os.Open(filepath.Join(repo, name))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			line = strings.TrimPrefix(line, "export ")
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			v = strings.TrimSpace(v)
			if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
				v = v[1 : len(v)-1]
			} else if i := strings.Index(v, " #"); i >= 0 {
				v = strings.TrimSpace(v[:i])
			}
			out[strings.TrimSpace(k)] = v
		}
		f.Close()
	}
	return out
}
