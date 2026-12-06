package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// The command-line tools origin's `pnpm download-vendors` puts in vendor/
// and electron-builder ships in Resources/<tool> (scripts/download-*.ts):
// the same versions and archives, pinned here by SHA-256, which origin's
// scripts do not check. The repo's scripts are read to catch a version
// bump on either side.
type k2VendorTool struct {
	name    string
	version string
	script  string // scripts/download-<name>.ts
	varName string // its version constant
	// assets by vendor platform (darwin-arm64, win32-x64, ...)
	assets map[string]k2Asset
	// keep maps an archive entry to its name in the tool's folder ("" drops
	// it).
	keep func(entry, platform string) string
	// stamp writes .version with the version, as download-bun.ts does.
	stamp bool
}

type k2Asset struct {
	url    string
	sha256 string
}

func k2Base(entry string) string { return path.Base(strings.TrimSuffix(entry, "/")) }

var k2VendorTools = []k2VendorTool{
	{
		name: "bun", version: "1.3.14", script: "download-bun.ts", varName: "BUN_VERSION", stamp: true,
		// Linux and Windows x64 take bun's baseline build: the default one
		// needs AVX2 and dies with SIGILL on CPUs without it (Celeron,
		// Atom, some VMs), taking every alma CLI command with it (Discord:
		// Taichi94). Every Intel Mac macOS 13 runs on has AVX2.
		assets: map[string]k2Asset{
			"darwin-arm64": {"https://github.com/oven-sh/bun/releases/download/bun-v1.3.14/bun-darwin-aarch64.zip", "d8b96221828ad6f97ac7ac0ab7e95872341af763001e8803e8267652c2652620"},
			"darwin-x64":   {"https://github.com/oven-sh/bun/releases/download/bun-v1.3.14/bun-darwin-x64.zip", "4183df3374623e5bab315c547cfa0974533cd457d86b73b639f7a87974cd6633"},
			"linux-x64":    {"https://github.com/oven-sh/bun/releases/download/bun-v1.3.14/bun-linux-x64-baseline.zip", "a063908ae08b7852ca10939bbdc6ceed3ddabce8fb9402dce83d65d73b36e6c7"},
			"linux-arm64":  {"https://github.com/oven-sh/bun/releases/download/bun-v1.3.14/bun-linux-aarch64.zip", "a27ffb63a8310375836e0d6f668ae17fa8d8d18b88c37c821c65331973a19a3b"},
			"win32-x64":    {"https://github.com/oven-sh/bun/releases/download/bun-v1.3.14/bun-windows-x64-baseline.zip", "538f9c846355d9e847b2671bc00c47da4229a0befb24df3282b739770f3b475f"},
		},
		// bun-<platform>/bun(.exe): only the binary.
		keep: func(entry, _ string) string {
			if b := k2Base(entry); (b == "bun" || b == "bun.exe") && strings.Count(strings.Trim(entry, "/"), "/") == 1 {
				return b
			}
			return ""
		},
	},
	{
		name: "uv", version: "0.6.6", script: "download-uv.ts", varName: "UV_VERSION",
		assets: map[string]k2Asset{
			"darwin-arm64": {"https://github.com/astral-sh/uv/releases/download/0.6.6/uv-aarch64-apple-darwin.tar.gz", "d0fb047593122746c7529960f8efd5d7d10d2cb230302f71158e9765ad37727b"},
			"darwin-x64":   {"https://github.com/astral-sh/uv/releases/download/0.6.6/uv-x86_64-apple-darwin.tar.gz", "c584b85e81df8d8ae8142876b80ae977e41c6bba14c57cc1061b6a87f361ad2e"},
			"linux-x64":    {"https://github.com/astral-sh/uv/releases/download/0.6.6/uv-x86_64-unknown-linux-gnu.tar.gz", "4c3426c4919d9f44633ab9884827fa1ad64ad8d993516d636eb955a3835c4a8c"},
			"linux-arm64":  {"https://github.com/astral-sh/uv/releases/download/0.6.6/uv-aarch64-unknown-linux-gnu.tar.gz", "37a543598cdb7d8fc9b74e6b1fe1fdf8b9a279c6137c7ff8396a88f69ec7a43c"},
			"win32-x64":    {"https://github.com/astral-sh/uv/releases/download/0.6.6/uv-x86_64-pc-windows-msvc.zip", "72d7866fac1a9f5e895ec632a0b8a98ea59627cb2c3b8e68af4fec899ee4b43b"},
		},
		// The tarballs hold <archive>/uv (origin keeps uv only); the Windows
		// zip holds its executables at the root (origin keeps them all).
		keep: func(entry, platform string) string {
			b := k2Base(entry)
			if platform == "win32-x64" {
				if !strings.Contains(strings.Trim(entry, "/"), "/") && strings.HasSuffix(b, ".exe") {
					return b
				}
				return ""
			}
			if b == "uv" {
				return b
			}
			return ""
		},
	},
	{
		name: "rtk", version: "v1.3.0", script: "download-rtk.ts", varName: "RTK_VERSION",
		assets: map[string]k2Asset{
			"darwin-arm64": {"https://github.com/rtk-ai/rtk/releases/download/v1.3.0/rtk-oss-aarch64-apple-darwin.tar.gz", "a6c8188d84e0f412418748febb2fe9ae819bf79974d7822384b072a7f9de10fc"},
			"darwin-x64":   {"https://github.com/rtk-ai/rtk/releases/download/v1.3.0/rtk-oss-x86_64-apple-darwin.tar.gz", "ba587b28643cdb883985b9546a8c919ca115f443c18d423549276f3211ae9fcb"},
			"linux-x64":    {"https://github.com/rtk-ai/rtk/releases/download/v1.3.0/rtk-oss-x86_64-unknown-linux-musl.tar.gz", "e24a74d05cc66fe7e4eaa31421198314bbb68ad434570141808c58ee2bf4035a"},
			"linux-arm64":  {"https://github.com/rtk-ai/rtk/releases/download/v1.3.0/rtk-oss-aarch64-unknown-linux-gnu.tar.gz", "3b25b27eb22eb07d0d2f65cff338efb93aa96aae6f2e37c92e5c824db848f125"},
			"win32-x64":    {"https://github.com/rtk-ai/rtk/releases/download/v1.3.0/rtk-oss-x86_64-pc-windows-msvc.zip", "dafffdafcaf7213a5ce125e5d1ffe17207ce93bbb7b69214199b0bef11dc1341"},
		},
		keep: func(entry, _ string) string {
			if b := k2Base(entry); b == "rtk" || b == "rtk.exe" {
				return b
			}
			return ""
		},
	},
	{
		name: "lark-cli", version: "1.0.51", script: "download-lark-cli.ts", varName: "LARK_CLI_VERSION",
		assets: map[string]k2Asset{
			"darwin-arm64": {"https://github.com/larksuite/cli/releases/download/v1.0.51/lark-cli-1.0.51-darwin-arm64.tar.gz", "8ec0d3422ea54c81e36044b135714dadd7be2b8846d69e44cc99b9523082f03c"},
			"darwin-x64":   {"https://github.com/larksuite/cli/releases/download/v1.0.51/lark-cli-1.0.51-darwin-amd64.tar.gz", "1026741418164589e0e1b7db42cb8eb920ad5ac275b17e9631eddb33a8f5dbd9"},
			"linux-x64":    {"https://github.com/larksuite/cli/releases/download/v1.0.51/lark-cli-1.0.51-linux-amd64.tar.gz", "307c5f0b03185da976911d9cf8ca7ccb0854eebc6ead6ae49f5293217161e70c"},
			"linux-arm64":  {"https://github.com/larksuite/cli/releases/download/v1.0.51/lark-cli-1.0.51-linux-arm64.tar.gz", "3011997357c0c2101dbcaf2ccc13ac4aa2f2b5c748e1d8570c1fa6571690df60"},
			"win32-x64":    {"https://github.com/larksuite/cli/releases/download/v1.0.51/lark-cli-1.0.51-windows-amd64.zip", "8836410697d5e196bfa8470dbf82d0ff7573ac409f3e986e735720245a725738"},
		},
		// The binary; origin deletes the CHANGELOG, LICENSE and README.
		keep: func(entry, _ string) string {
			if b := k2Base(entry); b == "lark-cli" || b == "lark-cli.exe" {
				return b
			}
			return ""
		},
	},
}

// k2CacheDir is where almapack keeps what it downloads.
func k2CacheDir(sub ...string) (string, error) {
	base := os.Getenv("ALMAPACK_CACHE")
	if base == "" {
		c, err := os.UserCacheDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(c, "almapack")
	}
	return filepath.Join(append([]string{base}, sub...)...), nil
}

// k2VendorPlatform is the vendor/ folder name of the target.
func (p *packer) k2VendorPlatform() string {
	return map[string]string{"darwin": "darwin", "windows": "win32", "linux": "linux"}[p.goos] + "-" +
		map[string]string{"amd64": "x64", "arm64": "arm64"}[p.goarch]
}

// k2StageVendor puts tool into dst: fetched and verified (-vendor fetch,
// the default, as origin's package script downloads them every build), or
// copied from the repo's vendor/ (-vendor repo, the old behaviour), or not
// at all (-vendor none). It reports whether it handled the tool; false
// leaves it to the repo copy.
func (p *packer) k2StageVendor(name, dst string) (bool, error) {
	switch p.k2.vendor {
	case "repo":
		return false, nil
	case "none":
		logf("Not bundling %s: -vendor none", name)
		return true, nil
	}
	for _, t := range k2VendorTools {
		if t.name != name {
			continue
		}
		if err := t.checkRepo(p.repo); err != nil {
			return true, err
		}
		dir, err := t.fetch(p.k2VendorPlatform())
		if err != nil {
			return true, fmt.Errorf("vendor %s: %w", name, err)
		}
		os.RemoveAll(dst)
		return true, copyTree(dir, dst)
	}
	return false, nil
}

// checkRepo fails when the repo's download script pins another version
// than almapack does: both must ship the same tool.
func (t k2VendorTool) checkRepo(repo string) error {
	b, err := os.ReadFile(filepath.Join(repo, "scripts", t.script))
	if err != nil {
		return nil // not origin's checkout: nothing to agree with
	}
	m := regexp.MustCompile(`const ` + t.varName + `\s*=\s*['"]([^'"]+)['"]`).FindSubmatch(b)
	if m == nil {
		return fmt.Errorf("vendor %s: no %s in scripts/%s", t.name, t.varName, t.script)
	}
	if v := string(m[1]); v != t.version {
		return fmt.Errorf("vendor %s: the repo's scripts/%s pins %s, almapack %s; update k2VendorTools (cmd/almapack/k2_vendor.go) with the new archives' SHA-256", t.name, t.script, v, t.version)
	}
	return nil
}

// fetch downloads, verifies and unpacks the tool for platform into the
// cache, once, and returns its folder.
func (t k2VendorTool) fetch(platform string) (string, error) {
	a, ok := t.assets[platform]
	if !ok {
		return "", fmt.Errorf("no %s build for %s", t.name, platform)
	}
	dir, err := k2CacheDir("vendor", t.name+"-"+t.version, platform)
	if err != nil {
		return "", err
	}
	marker := filepath.Join(dir, ".almapack-sha256")
	if b, err := os.ReadFile(marker); err == nil && strings.TrimSpace(string(b)) == a.sha256 {
		return dir, nil
	}
	archive, err := k2Download(a.url, a.sha256)
	if err != nil {
		return "", err
	}
	defer os.Remove(archive)
	tmp := dir + ".tmp"
	os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	n, err := k2Unpack(archive, a.url, tmp, func(entry string) string { return t.keep(entry, platform) })
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "", fmt.Errorf("%s holds no %s binary", a.url, t.name)
	}
	if t.stamp {
		if err := os.WriteFile(filepath.Join(tmp, ".version"), []byte(t.version), 0o644); err != nil {
			return "", err
		}
	}
	os.RemoveAll(dir)
	if err := os.Rename(tmp, dir); err != nil {
		return "", err
	}
	if err := os.WriteFile(marker, []byte(a.sha256+"\n"), 0o644); err != nil {
		return "", err
	}
	logf("Fetched %s %s for %s (sha256 %s…)", t.name, t.version, platform, a.sha256[:12])
	return dir, nil
}

// k2Download fetches url into a temporary file and checks its SHA-256,
// retrying a transient failure as origin's download scripts do. GitHub's
// release downloads fail in bursts of 504s that last minutes, so the retries
// span about three minutes.
//
// github.com's release-download URLs can also answer every request with a
// 504 for hours, for some repos only, while the REST API serves the same
// asset: from the third attempt on, such a URL is swapped for the API's.
func k2Download(url, sum string) (string, error) {
	var last error
	src := url
	for attempt := 1; attempt <= 8; attempt++ {
		if attempt > 1 {
			time.Sleep(time.Duration(min(attempt*5, 30)) * time.Second)
		}
		if attempt >= 3 && src == url {
			if alt, err := k2GithubAPIAsset(url); err == nil && alt != "" {
				logf("Switching to the GitHub API for %s", url)
				src = alt
			}
		}
		f, err := os.CreateTemp("", "almapack-dl-*")
		if err != nil {
			return "", err
		}
		h := sha256.New()
		err = func() error {
			client := &http.Client{Timeout: 15 * time.Minute}
			req, err := k2GithubRequest(src)
			if err != nil {
				return err
			}
			req.Header.Set("Accept", "application/octet-stream")
			resp, err := client.Do(req)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("%s: %s", src, resp.Status)
			}
			_, err = io.Copy(io.MultiWriter(f, h), resp.Body)
			return err
		}()
		f.Close()
		if err == nil {
			if got := hex.EncodeToString(h.Sum(nil)); got != sum {
				os.Remove(f.Name())
				return "", fmt.Errorf("%s: sha256 %s, pinned %s", url, got, sum)
			}
			return f.Name(), nil
		}
		os.Remove(f.Name())
		last = err
	}
	return "", last
}

var k2ReleaseURL = regexp.MustCompile(`^https://github\.com/([^/]+)/([^/]+)/releases/download/([^/]+)/([^/?#]+)$`)

// k2GithubAPIBase is api.github.com; tests point it at a local server.
var k2GithubAPIBase = "https://api.github.com"

// k2GithubRequest is a GET of u. A request to the API carries a User-Agent
// and CI's token (ALMA_DL_TOKEN), so the runners' shared IPs stay clear of
// the anonymous rate limit; Go drops the token on the redirect to the CDN,
// which is another host.
func k2GithubRequest(u string) (*http.Request, error) {
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(u, k2GithubAPIBase+"/") {
		req.Header.Set("User-Agent", "almapack")
		if tok := os.Getenv("ALMA_DL_TOKEN"); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	}
	return req, nil
}

// k2GithubAPIAsset is the API URL of the asset a github.com release-download
// URL names, or "" when u is not one.
func k2GithubAPIAsset(u string) (string, error) {
	m := k2ReleaseURL.FindStringSubmatch(u)
	if m == nil {
		return "", nil
	}
	req, err := k2GithubRequest(fmt.Sprintf("%s/repos/%s/%s/releases/tags/%s", k2GithubAPIBase, m[1], m[2], m[3]))
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := (&http.Client{Timeout: time.Minute}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: %s", req.URL, resp.Status)
	}
	var rel struct {
		Assets []struct{ Name, URL string } `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return "", err
	}
	for _, a := range rel.Assets {
		if a.Name == m[4] {
			return a.URL, nil
		}
	}
	return "", fmt.Errorf("%s: no asset %s", req.URL, m[4])
}

// k2Unpack extracts the entries keep names (a .zip or a .tar.gz, by url)
// into dir, executable, and returns how many.
func k2Unpack(archive, url, dir string, keep func(string) string) (int, error) {
	n := 0
	write := func(name string, r io.Reader) error {
		if strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
			return fmt.Errorf("bad entry name %q", name)
		}
		out, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, r); err != nil {
			out.Close()
			return err
		}
		n++
		return out.Close()
	}
	if strings.HasSuffix(url, ".zip") {
		zr, err := zip.OpenReader(archive)
		if err != nil {
			return 0, err
		}
		defer zr.Close()
		for _, f := range zr.File {
			if f.FileInfo().IsDir() || strings.HasPrefix(f.Name, "__MACOSX/") {
				continue
			}
			name := keep(f.Name)
			if name == "" {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return n, err
			}
			err = write(name, rc)
			rc.Close()
			if err != nil {
				return n, err
			}
		}
		return n, nil
	}
	if !strings.HasSuffix(url, ".tar.gz") {
		return 0, errors.New("unknown archive type: " + url)
	}
	f, err := os.Open(archive)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return 0, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return n, nil
		}
		if err != nil {
			return n, err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if name := keep(h.Name); name != "" {
			if err := write(name, tr); err != nil {
				return n, err
			}
		}
	}
}

// k2EnsureCLI builds the CLI bundles origin's package script builds before
// packaging (pnpm build:tui, pnpm build:computer-use-mcp) when the repo
// lacks them; -vendor repo or none ships what the checkout has.
func (p *packer) k2EnsureCLI() error {
	if p.k2.vendor != "fetch" {
		return nil
	}
	for _, b := range []struct{ out, script string }{
		{"bin/tui.mjs", "build:tui"},
		{"bin/alma-computer-use-mcp.mjs", "build:computer-use-mcp"},
	} {
		if exists(filepath.Join(p.repo, b.out)) {
			continue
		}
		if !k2HasScript(p.repo, b.script) {
			logf("Not building %s: the repo has no %s script", b.out, b.script)
			continue
		}
		logf("pnpm %s in %s (%s is missing)", b.script, p.repo, b.out)
		if err := command(p.repo, nil, "pnpm", b.script); err != nil {
			return err
		}
		if !exists(filepath.Join(p.repo, b.out)) {
			return fmt.Errorf("pnpm %s made no %s", b.script, b.out)
		}
	}
	return nil
}

func k2HasScript(repo, name string) bool {
	b, err := os.ReadFile(filepath.Join(repo, "package.json"))
	return err == nil && strings.Contains(string(b), `"`+name+`"`)
}
