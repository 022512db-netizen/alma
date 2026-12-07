package workspaces

// A project's additional folders: parseAdditionalPaths and
// renderProjectFolders of electron/projectFolders.ts. The route that writes
// them (PUT /api/workspaces/:id/additional-paths) stays Node's.

import (
	"encoding/json"
	"strings"
)

// ParseAdditionalPaths is parseAdditionalPaths: the stored column as a
// list, nil for null, bad JSON or anything that is not a string array.
func ParseAdditionalPaths(raw any) []string {
	s, ok := raw.(string)
	if !ok || s == "" {
		return nil
	}
	var v []any
	if json.Unmarshal([]byte(s), &v) != nil {
		return nil
	}
	var out []string
	for _, x := range v {
		p, ok := x.(string)
		if !ok || p == "" {
			continue
		}
		dup := false
		for _, q := range out {
			if q == p {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, p)
		}
	}
	return out
}

// AdditionalPaths is the row's additional folders.
func (w *workspace) AdditionalPaths() []string {
	return ParseAdditionalPaths(w.obj.Val("additionalPaths"))
}

// renderProjectFolders is renderProjectFolders: "" without additional folders.
func renderProjectFolders(mainPath string, additional []string) string {
	if len(additional) == 0 {
		return ""
	}
	lines := []string{
		"<project_folders>",
		"This project spans more than one folder. Working directory (main folder): " + mainPath,
		"Additional folders that are part of this project:",
	}
	for _, p := range additional {
		lines = append(lines, "- "+p)
	}
	lines = append(lines,
		"Read, search and edit files in any of these folders with absolute paths, as freely as in the working directory; run commands there with `cd <folder> && …`. Keep new files in the folder they belong to.",
		"</project_folders>")
	return strings.Join(lines, "\n")
}
