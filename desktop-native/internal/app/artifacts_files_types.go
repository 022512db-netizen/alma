package app

// File kinds for the Files tab: FileTypeIcon.tsx's icon map,
// fileTypeUtils.ts's preview types and fileTreeFilter.ts's filter.

import (
	"path"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// artFileIcon is FileTypeIcon's getIcon.
func artFileIcon(filename string) *ui.SVG {
	name := strings.ToLower(filename)
	ext := artExt(name)
	switch {
	case name == "package.json" || name == "package-lock.json":
		return artFIPackage
	case name == "tsconfig.json" || name == "jsconfig.json":
		return artFISettings
	case name == ".gitignore" || name == ".gitattributes":
		return artFIGitBranch
	case name == ".env" || strings.HasPrefix(name, ".env."):
		return artFILock
	case name == "dockerfile" || strings.HasPrefix(name, "dockerfile."):
		return artFITerminal
	case name == "license" || name == "license.md" || name == "license.txt":
		return artFIScrollText
	case name == "readme.md" || name == "readme":
		return artFIFileText
	}
	switch ext {
	case "js", "mjs", "cjs", "ts":
		return artFIBraces
	case "jsx", "tsx":
		return artFICode
	case "html", "htm":
		return artFIGlobe
	case "css", "scss", "sass", "less":
		return artFIPalette
	case "json":
		return artFIFileJson
	case "yaml", "yml", "xml", "toml":
		return artFIFileCode
	case "md", "mdx", "txt", "rtf":
		return artFIFileText
	case "py", "rb", "go", "rs", "java", "kt", "kts", "swift", "c", "h", "cpp", "cc", "cxx", "hpp", "cs", "php", "lua", "r", "pl", "pm":
		return artFIFileCode
	case "sh", "bash", "zsh", "fish", "ps1", "psm1", "bat", "cmd":
		return artFITerminal
	case "ini", "cfg", "conf":
		return artFICog
	case "env":
		return artFILock
	case "sql", "db", "sqlite", "sqlite3":
		return artFIDatabase
	case "png", "jpg", "jpeg", "gif", "bmp", "webp", "ico", "tiff", "tif", "svg":
		return artFIFileImage
	case "mp4", "webm", "avi", "mov", "mkv", "flv":
		return artFIFileVideo
	case "mp3", "wav", "ogg", "flac", "aac", "m4a":
		return artFIFileAudio
	case "zip", "rar", "7z", "tar", "gz", "bz2", "xz":
		return artFIFileArchive
	case "pdf", "doc", "docx":
		return artFIFileText
	case "xls", "xlsx", "csv":
		return artFIFileSpreadsheet
	case "ppt", "pptx", "ttf", "otf", "woff", "woff2", "eot":
		return artFIFileType
	case "pem", "crt", "key", "cer", "p12", "pfx":
		return artFIFileKey
	case "lock":
		return artFILock
	case "log":
		return artFIHash
	}
	return artFIFile
}

// artExt is filePath.split('.').pop(): the text after the last dot, or
// the whole name when it has none.
func artExt(p string) string {
	p = strings.ToLower(p)
	if i := strings.LastIndexByte(p, '.'); i >= 0 {
		return p[i+1:]
	}
	return p
}

// File preview types (FilePreviewType).
const (
	artKindText        = "text"
	artKindImage       = "image"
	artKindPDF         = "pdf"
	artKindDocx        = "docx"
	artKindExcel       = "excel"
	artKindPptx        = "pptx"
	artKindZip         = "zip"
	artKindVideo       = "video"
	artKindAudio       = "audio"
	artKindDir         = "directory"
	artKindUnsupported = "unsupported"
)

// artIsBundleExt reports whether p has a macOS bundle/package extension
// whose entry on disk is a directory (e.g. .app, .framework, .xcodeproj).
func artIsBundleExt(p string) bool {
	base := path.Base(strings.ReplaceAll(p, "\\", "/"))
	i := strings.LastIndexByte(base, '.')
	if i <= 0 || i == len(base)-1 {
		return false
	}
	switch strings.ToLower(base[i+1:]) {
	case "app", "framework", "bundle", "kext", "plugin", "xcodeproj", "xcworkspace",
		"playground", "dsym", "rtfd", "scptd", "xpc", "appex", "prefpane",
		"qlgenerator", "mdimporter":
		return true
	}
	return false
}

// artPreviewKind is getFileTypeInfo's type: unknown extensions are text.
func artPreviewKind(p string) string {
	base := path.Base(strings.ReplaceAll(p, "\\", "/"))
	ext := ""
	if i := strings.LastIndexByte(base, '.'); i >= 0 {
		ext = strings.ToLower(base[i+1:])
	}
	switch ext {
	case "png", "jpg", "jpeg", "gif", "webp", "svg", "ico", "bmp", "avif":
		return artKindImage
	case "pdf":
		return artKindPDF
	case "docx":
		return artKindDocx
	case "pptx":
		return artKindPptx
	case "doc", "ppt", "pages", "numbers",
		"dmg", "pkg", "exe", "msi", "apk", "aab", "ipa", "deb", "rpm", "appimage":
		return artKindUnsupported
	case "zip", "jar", "war", "ear":
		return artKindZip
	case "xlsx", "xls":
		return artKindExcel
	case "mp4", "webm", "mov", "avi", "mkv", "m4v", "ogv":
		return artKindVideo
	case "mp3", "wav", "ogg", "flac", "aac", "m4a", "wma", "aiff", "opus":
		return artKindAudio
	}
	if artIsBundleExt(p) {
		return artKindUnsupported
	}
	return artKindText
}

// artIsMarkdown is isMarkdownFile.
func artIsMarkdown(p string) bool {
	switch artExt(p) {
	case "md", "mdx", "markdown":
		return true
	}
	return false
}

// artIsHTML is /\.html?$/i.
func artIsHTML(p string) bool {
	l := strings.ToLower(p)
	return strings.HasSuffix(l, ".html") || strings.HasSuffix(l, ".htm")
}

// ---- fileTreeFilter.ts ----

const artFilterLimit = 500

// artFilterTokens is parseFileFilterTokens.
func artFilterTokens(q string) []string {
	var out []string
	for _, t := range strings.Fields(strings.ToLower(strings.TrimSpace(q))) {
		if t = strings.ReplaceAll(t, "\\", "/"); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// artFiltered is FilteredFileTree.
type artFiltered struct {
	nodes        []*api.ArtFileNode
	autoExpanded map[string]bool
	matches      int
	limited      bool
}

// artFilterTree is filterFileTree: a matching node is a result (its
// children kept for explicit expansion); a directory that does not match
// stays only for its matching descendants, and is expanded to show them.
func artFilterTree(nodes []*api.ArtFileNode, tokens []string, limit int) artFiltered {
	r := artFiltered{autoExpanded: map[string]bool{}}
	var visit func([]*api.ArtFileNode) []*api.ArtFileNode
	visit = func(cands []*api.ArtFileNode) []*api.ArtFileNode {
		var out []*api.ArtFileNode
		for _, n := range cands {
			if r.limited {
				break
			}
			lp := strings.ToLower(strings.ReplaceAll(n.Path, "\\", "/"))
			match := true
			for _, t := range tokens {
				if !strings.Contains(lp, t) {
					match = false
					break
				}
			}
			if match {
				if r.matches >= limit {
					r.limited = true
					break
				}
				r.matches++
				out = append(out, n)
				continue
			}
			if n.Type != "directory" {
				continue
			}
			if kids := visit(n.Children); len(kids) > 0 {
				r.autoExpanded[n.Path] = true
				cp := *n
				cp.Children = kids
				out = append(out, &cp)
			}
		}
		return out
	}
	r.nodes = visit(nodes)
	return r
}

// artHighlightSpans splits name into spans, the first occurrence of each
// token highlighted (renderHighlightedName).
func artHighlightSpans(name string, tokens []string, fg, hl ui.Color) []ui.Span {
	lower := strings.ToLower(name)
	type rg struct{ a, b int }
	var rs []rg
	for _, t := range tokens {
		if i := strings.Index(lower, t); i >= 0 {
			rs = append(rs, rg{i, i + len(t)})
		}
	}
	if len(rs) == 0 || len(lower) != len(name) {
		return []ui.Span{{Text: name, Color: fg}}
	}
	for i := 1; i < len(rs); i++ {
		for j := i; j > 0 && rs[j].a < rs[j-1].a; j-- {
			rs[j], rs[j-1] = rs[j-1], rs[j]
		}
	}
	var out []ui.Span
	cur := 0
	for _, r := range rs {
		if r.a < cur {
			continue
		}
		if r.a > cur {
			out = append(out, ui.Span{Text: name[cur:r.a], Color: fg})
		}
		out = append(out, ui.Span{Text: name[r.a:r.b], Color: fg, Background: hl, Radius: 2})
		cur = r.b
	}
	if cur < len(name) {
		out = append(out, ui.Span{Text: name[cur:], Color: fg})
	}
	return out
}

// artFindNode finds the node at p.
func artFindNode(nodes []*api.ArtFileNode, p string) *api.ArtFileNode {
	for _, n := range nodes {
		if n.Path == p {
			return n
		}
		if n.Type == "directory" && strings.HasPrefix(p, n.Path+"/") {
			if f := artFindNode(n.Children, p); f != nil {
				return f
			}
		}
	}
	return nil
}

// artAllDirs lists every directory path (expand all).
func artAllDirs(nodes []*api.ArtFileNode, out map[string]bool) {
	for _, n := range nodes {
		if n.Type == "directory" {
			out[n.Path] = true
			artAllDirs(n.Children, out)
		}
	}
}

// artParentDirs is getParentPaths of a workspace-relative path.
func artParentDirs(p string) []string {
	parts := strings.Split(p, "/")
	var out []string
	for i := 1; i < len(parts); i++ {
		out = append(out, strings.Join(parts[:i], "/"))
	}
	return out
}
