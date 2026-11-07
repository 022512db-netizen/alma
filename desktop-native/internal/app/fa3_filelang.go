package app

// fa3_filelang.go: the Files code view highlights a file only in the
// languages fileWatcher.ts's detectLanguage names, as FilePreview passes
// that language to Shiki: an .svg is "svg", which Shiki does not know, so
// its source shows plain, and any other extension is "plaintext".

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui/editor"
)

var fa3DetectLangExt = map[string]bool{
	".ts": true, ".tsx": true, ".js": true, ".jsx": true, ".json": true, ".html": true, ".htm": true,
	".css": true, ".scss": true, ".sass": true, ".less": true, ".md": true, ".mdx": true, ".py": true,
	".rb": true, ".go": true, ".rs": true, ".java": true, ".kt": true, ".swift": true, ".c": true,
	".cpp": true, ".h": true, ".hpp": true, ".cs": true, ".php": true, ".sql": true, ".sh": true,
	".bash": true, ".zsh": true, ".yaml": true, ".yml": true, ".toml": true, ".xml": true,
	".vue": true, ".svelte": true,
}

// fa3FileLang is the language the Files code view highlights path in, nil
// for plain text.
func fa3FileLang(path string) *editor.Language {
	if !fa3DetectLangExt[strings.ToLower(filepath.Ext(path))] {
		return nil
	}
	return editor.LanguageFor(path)
}
