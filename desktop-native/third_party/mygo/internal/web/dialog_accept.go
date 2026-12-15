package web

import (
	"strings"

	"github.com/egoist/mygo/internal/platform"
)

// fileDialogAccept turns FileFilters into an HTML <input type="file"> accept
// value (".png,.jpg,.pdf"). Any wildcard filter ("*" or ".*") leaves accept
// empty so the browser offers all files.
func fileDialogAccept(filters []platform.FileFilter) string {
	if len(filters) == 0 {
		return ""
	}
	seen := map[string]bool{}
	var exts []string
	for _, f := range filters {
		for _, raw := range f.Extensions {
			ext := strings.TrimSpace(raw)
			if ext == "" {
				continue
			}
			ext = strings.TrimPrefix(ext, "*")
			ext = strings.TrimPrefix(ext, ".")
			if ext == "" || ext == "*" {
				return ""
			}
			norm := "." + strings.ToLower(ext)
			if !seen[norm] {
				seen[norm] = true
				exts = append(exts, norm)
			}
		}
	}
	return strings.Join(exts, ",")
}

// saveDialogName picks a browser download filename from SaveDialogOptions.
func saveDialogName(defaultPath string, filters []platform.FileFilter) string {
	name := strings.ReplaceAll(strings.TrimSpace(defaultPath), "\\", "/")
	name = strings.TrimRight(name, "/")
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		name = "download"
	}
	if !strings.Contains(name, ".") {
		for _, f := range filters {
			for _, raw := range f.Extensions {
				ext := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(raw), "*"), ".")
				if ext != "" && ext != "*" {
					return name + "." + ext
				}
			}
		}
	}
	return name
}
