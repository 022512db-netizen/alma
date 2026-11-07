package app

import (
	"embed"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// devicons are the devicon "original" SVGs (MIT, devicons/devicon) the
// Electron LanguageIcon loads from jsDelivr, bundled so code-block headers
// show the same coloured logos offline. Names it maps but devicon lacks
// (django, graphql, jest, less, rails) fail to load there and show no
// icon; they are absent here too.
//
//go:embed devicons/*.svg
var deviconFS embed.FS

var languageIconMap = map[string]string{
	"javascript": "javascript", "js": "javascript", "typescript": "typescript", "ts": "typescript",
	"python": "python", "py": "python", "java": "java", "c": "c", "c++": "cplusplus", "cpp": "cplusplus",
	"c#": "csharp", "csharp": "csharp", "cs": "csharp", "go": "go", "golang": "go", "rust": "rust", "rs": "rust",
	"ruby": "ruby", "rb": "ruby", "php": "php", "swift": "swift", "kotlin": "kotlin", "kt": "kotlin",
	"scala": "scala", "r": "r", "perl": "perl", "lua": "lua", "dart": "dart", "elixir": "elixir",
	"erlang": "erlang", "haskell": "haskell", "clojure": "clojure", "fsharp": "fsharp", "f#": "fsharp",
	"julia": "julia", "ocaml": "ocaml", "zig": "zig",
	"html": "html5", "html5": "html5", "css": "css3", "css3": "css3", "sass": "sass", "scss": "sass",
	"less": "less", "tailwind": "tailwindcss", "tailwindcss": "tailwindcss",
	"react": "react", "jsx": "react", "tsx": "react", "vue": "vuejs", "vuejs": "vuejs", "angular": "angularjs",
	"svelte": "svelte", "nextjs": "nextjs", "nuxt": "nuxtjs", "nuxtjs": "nuxtjs", "nestjs": "nestjs",
	"express": "express", "fastapi": "fastapi", "django": "django", "flask": "flask", "rails": "rails",
	"laravel": "laravel", "spring": "spring",
	"json": "json", "yaml": "yaml", "yml": "yaml", "xml": "xml", "toml": "tomcat", "graphql": "graphql",
	"sql": "azuresqldatabase", "mysql": "mysql", "postgresql": "postgresql", "postgres": "postgresql",
	"mongodb": "mongodb", "redis": "redis",
	"docker": "docker", "dockerfile": "docker", "kubernetes": "kubernetes", "k8s": "kubernetes",
	"terraform": "terraform", "ansible": "ansible", "nginx": "nginx", "apache": "apache",
	"bash": "bash", "shell": "bash", "sh": "bash", "zsh": "bash", "powershell": "powershell", "ps1": "powershell",
	"markdown": "markdown", "md": "markdown", "latex": "latex", "tex": "latex", "git": "git",
	"android": "android", "ios": "apple",
	"vim": "vim", "neovim": "neovim", "vscode": "vscode", "nodejs": "nodejs", "node": "nodejs", "npm": "npm",
	"yarn": "yarn", "webpack": "webpack", "vite": "vitejs", "babel": "babel", "eslint": "eslint", "jest": "jest",
	"cmake": "cmake", "gradle": "gradle", "maven": "maven",
}

var (
	deviconMu    sync.Mutex
	deviconCache = map[string]*ui.SVG{}
)

// langIcon is the language's devicon, or nil when Electron shows none.
func langIcon(lang string) *ui.SVG {
	name, ok := languageIconMap[strings.ToLower(strings.TrimSpace(lang))]
	if !ok {
		return nil
	}
	deviconMu.Lock()
	defer deviconMu.Unlock()
	if s, ok := deviconCache[name]; ok {
		return s
	}
	var s *ui.SVG
	if data, err := deviconFS.ReadFile("devicons/" + name + ".svg"); err == nil {
		s, _ = ui.ParseSVG(data)
	}
	deviconCache[name] = s
	return s
}
