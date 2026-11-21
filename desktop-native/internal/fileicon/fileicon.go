// Package fileicon is a file's type as a picture: the Material Icon Theme
// icons (MIT, github.com/material-extensions/vscode-material-icon-theme),
// the file icons VS Code users know and the Electron app shows. The system's
// own icons know only the types some app on this computer has claimed, and
// give every other file the same blank page.
//
// icons_gen.go holds the icons named here; `node gen.mjs` (from the repo's
// node_modules) writes it again after a name is added.
package fileicon

//go:generate node gen.mjs

import (
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// byName is a file known by its whole name, lowercased.
var byName = map[string]string{
	"dockerfile": "docker", "containerfile": "docker", ".dockerignore": "docker",
	"makefile": "makefile", "gnumakefile": "makefile", "justfile": "makefile",
	"cmakelists.txt": "cmake",
	"package.json":   "nodejs", "package-lock.json": "nodejs", ".npmrc": "nodejs", ".nvmrc": "nodejs",
	"pnpm-lock.yaml": "pnpm", "pnpm-workspace.yaml": "pnpm",
	"yarn.lock": "yarn", ".yarnrc": "yarn", ".yarnrc.yml": "yarn",
	"bun.lock": "bun", "bun.lockb": "bun", "bunfig.toml": "bun",
	"deno.json": "deno", "deno.jsonc": "deno", "deno.lock": "deno",
	"go.mod": "go-mod", "go.sum": "go-mod", "go.work": "go-mod", "go.work.sum": "go-mod",
	"cargo.toml": "rust", "cargo.lock": "rust",
	"gemfile": "ruby", "gemfile.lock": "ruby", "rakefile": "ruby",
	"requirements.txt": "python", "pyproject.toml": "python", "pipfile": "python", "pipfile.lock": "python", "uv.lock": "python",
	"build.gradle": "gradle", "build.gradle.kts": "gradle", "settings.gradle": "gradle", "settings.gradle.kts": "gradle", "gradlew": "gradle",
	"pom.xml":    "maven",
	".gitignore": "git", ".gitattributes": "git", ".gitmodules": "git", ".gitkeep": "git",
	".editorconfig": "editorconfig",
	".prettierrc":   "prettier", ".prettierignore": "prettier",
	".eslintrc": "eslint", ".eslintignore": "eslint",
	"claude.md": "claude", "agents.md": "claude",
	"nginx.conf": "nginx",
	".vimrc":     "vim",
	".bashrc":    "console", ".zshrc": "console", ".zshenv": "console", ".profile": "console", ".bash_profile": "console",
}

// byPrefix is a file whose lowercased name starts so (README.md,
// LICENSE-MIT, tsconfig.node.json, …), checked in this order.
var byPrefix = [][2]string{
	{"readme", "readme"}, {"license", "license"}, {"licence", "license"}, {"copying", "license"},
	{"changelog", "changelog"}, {"changes.md", "changelog"},
	{"tsconfig", "tsconfig"}, {"jsconfig", "tsconfig"},
	{"vite.config.", "vite"}, {"vitest.config.", "vite"},
	{"eslint.config.", "eslint"}, {".eslintrc", "eslint"},
	{"prettier.config.", "prettier"}, {".prettierrc", "prettier"},
	{"tailwind.config.", "tailwindcss"},
	{"docker-compose", "docker"}, {"compose.yaml", "docker"}, {"compose.yml", "docker"}, {"dockerfile", "docker"},
	{".env", "tune"},
	{"playwright.config.", "playwright"}, {"jest.config.", "jest"},
	{"next.config.", "next"}, {"nuxt.config.", "nuxt"}, {"astro.config.", "astro-config"},
}

// bySuffix is a file whose lowercased name ends so, longer than one
// extension: a test, a declaration file.
var bySuffix = [][2]string{
	{".d.ts", "typescript-def"}, {".d.mts", "typescript-def"}, {".d.cts", "typescript-def"},
	{".test.ts", "test-ts"}, {".spec.ts", "test-ts"},
	{".test.tsx", "test-jsx"}, {".spec.tsx", "test-jsx"}, {".test.jsx", "test-jsx"}, {".spec.jsx", "test-jsx"},
	{".test.js", "test-js"}, {".spec.js", "test-js"}, {".test.mjs", "test-js"},
	{"_test.go", "go"},
}

// byExt is a file by its extension, lowercased, without the dot.
var byExt = map[string]string{
	// writing
	"md": "markdown", "markdown": "markdown", "mdown": "markdown", "mdx": "mdx",
	"txt": "document", "text": "document", "rtf": "document", "org": "document", "rst": "document", "adoc": "document",
	"pdf": "pdf",
	"doc": "word", "docx": "word", "odt": "word", "pages": "word",
	"xls": "table", "xlsx": "table", "csv": "table", "tsv": "table", "ods": "table", "numbers": "table",
	"ppt": "powerpoint", "pptx": "powerpoint", "odp": "powerpoint", "key": "powerpoint",
	"tex": "tex", "bib": "tex", "sty": "tex", "cls": "tex", "typ": "typst",
	"ipynb": "jupyter",
	"log":   "log",
	"diff":  "diff", "patch": "diff",
	// pictures, sound, film, type
	"png": "image", "jpg": "image", "jpeg": "image", "gif": "image", "webp": "image", "bmp": "image",
	"tif": "image", "tiff": "image", "heic": "image", "heif": "image", "avif": "image", "ico": "image", "icns": "image", "psd": "image",
	"svg": "svg",
	"mp4": "video", "mov": "video", "mkv": "video", "webm": "video", "avi": "video", "m4v": "video",
	"mp3": "audio", "wav": "audio", "m4a": "audio", "flac": "audio", "aac": "audio", "ogg": "audio", "opus": "audio", "aiff": "audio",
	"ttf": "font", "otf": "font", "woff": "font", "woff2": "font", "ttc": "font",
	"fig": "figma", "sketch": "sketch",
	"blend": "blender", "obj": "3d", "stl": "3d", "fbx": "3d", "glb": "3d", "gltf": "3d", "usdz": "3d",
	// code
	"ts": "typescript", "mts": "typescript", "cts": "typescript",
	"tsx": "react-ts", "jsx": "react",
	"js": "javascript", "mjs": "javascript", "cjs": "javascript",
	"py": "python", "pyi": "python", "pyw": "python",
	"go":    "go",
	"rs":    "rust",
	"swift": "swift",
	"kt":    "kotlin", "kts": "kotlin",
	"java": "java", "class": "java", "jar": "java",
	"c": "c", "h": "h",
	"cc": "cpp", "cpp": "cpp", "cxx": "cpp", "c++": "cpp", "hh": "hpp", "hpp": "hpp", "hxx": "hpp",
	"m": "objective-c", "mm": "objective-cpp",
	"cs": "csharp", "csproj": "visualstudio", "sln": "visualstudio", "fs": "fsharp",
	"rb": "ruby", "erb": "ruby",
	"php": "php",
	"lua": "lua", "luau": "luau",
	"zig": "zig", "dart": "dart", "ex": "elixir", "exs": "elixir", "erl": "erlang",
	"hs": "haskell", "scala": "scala", "sc": "scala", "clj": "clojure", "cljs": "clojure",
	"ml": "ocaml", "mli": "ocaml", "elm": "elm", "jl": "julia", "nim": "nim", "cr": "crystal", "gleam": "gleam", "odin": "odin",
	"r": "r", "pl": "perl", "pm": "perl", "sol": "solidity", "asm": "assembly", "s": "assembly",
	"wasm": "webassembly", "wat": "webassembly",
	"applescript": "applescript", "scpt": "applescript",
	"sh": "console", "bash": "console", "zsh": "console", "fish": "console", "command": "console",
	"ps1": "powershell", "psm1": "powershell", "bat": "console", "cmd": "console",
	"vim": "vim",
	// web
	"html": "html", "htm": "html", "xhtml": "html",
	"css": "css", "scss": "sass", "sass": "sass", "less": "less",
	"vue": "vue", "svelte": "svelte", "astro": "astro",
	"pug": "pug", "hbs": "handlebars", "handlebars": "handlebars", "twig": "twig", "liquid": "liquid",
	"njk": "nunjucks", "jinja": "jinja", "j2": "jinja",
	"graphql": "graphql", "gql": "graphql",
	"http": "http", "rest": "http",
	"url": "url", "webloc": "url",
	// data, settings
	"json": "json", "jsonc": "json", "json5": "json", "jsonl": "json", "ndjson": "json", "geojson": "json",
	"yaml": "yaml", "yml": "yaml",
	"toml": "toml",
	"xml":  "xml", "plist": "xml", "xsd": "xml", "xsl": "xml",
	"ini": "settings", "cfg": "settings", "conf": "settings", "config": "settings", "properties": "settings",
	"env":  "tune",
	"lock": "lock",
	"sql":  "database", "db": "database", "sqlite": "database", "sqlite3": "database", "prisma": "prisma",
	"proto": "proto",
	"tf":    "terraform", "tfvars": "terraform", "hcl": "terraform",
	"nix":    "nix",
	"gradle": "gradle", "cmake": "cmake",
	// keys, archives, programs
	"pem": "certificate", "crt": "certificate", "cer": "certificate", "p12": "certificate",
	"pub": "key", "gpg": "key", "asc": "key",
	"zip": "zip", "tar": "zip", "gz": "zip", "tgz": "zip", "bz2": "zip", "xz": "zip", "7z": "zip", "rar": "zip", "zst": "zip",
	"dmg": "zip", "pkg": "zip", "deb": "zip", "rpm": "zip", "apk": "android", "ipa": "zip",
	"exe": "exe", "msi": "exe", "dll": "exe",
}

// Name is the icon a file of this name has; "document" for one of a kind
// it does not know.
func Name(file string) string {
	base := strings.ToLower(filepath.Base(file))
	if n, ok := byName[base]; ok {
		return n
	}
	for _, s := range bySuffix {
		if strings.HasSuffix(base, s[0]) {
			return s[1]
		}
	}
	for _, s := range byPrefix {
		if strings.HasPrefix(base, s[0]) {
			return s[1]
		}
	}
	if ext := strings.TrimPrefix(filepath.Ext(base), "."); ext != "" {
		if n, ok := byExt[ext]; ok {
			return n
		}
	}
	return "document"
}

var (
	mu     sync.Mutex
	parsed = map[string]*ui.SVG{}
)

// For is a file's icon, in the icon set's own colors (show it with
// ui.Image, not ui.Icon, which paints it in one color).
func For(file string) *ui.SVG {
	return ByName(Name(file))
}

// ByName is the icon of that name, or the plain page where there is none.
func ByName(name string) *ui.SVG {
	mu.Lock()
	defer mu.Unlock()
	if s, ok := parsed[name]; ok {
		return s
	}
	src, ok := svgs[name]
	if !ok {
		src = svgs["document"]
	}
	s, err := ui.ParseSVG([]byte(src))
	if err != nil {
		s = nil
	}
	parsed[name] = s
	return s
}
