package app

import "github.com/yetone/alma/desktop-native/internal/api"

// Settings → User Interface → Tool Card Default Expand, which the native
// rail never read: whatever was chosen, every tool row started closed.
// Auto opens Edit, Write and Bash (their diff and output are what one reads
// a turn for), Always opens every row, Never none. The choice is taken as
// a row is first shown; a click on the row overrides it as before.

// ux25ToolOpen is whether the rail row rowKey for pt is open, its default
// set from the setting the first time it is asked.
func (a *App) ux25ToolOpen(rows map[string]bool, rowKey string, pt *api.Part) bool {
	if v, ok := rows[rowKey]; ok {
		return v
	}
	v := ux25ToolDefaultOpen(a.ux25ToolExpandMode(), msgToolName(pt))
	rows[rowKey] = v
	return v
}

func (a *App) ux25ToolExpandMode() string {
	u, _ := a.settingsTree["ui"].(map[string]any)
	if s, _ := u["toolCardDefaultExpand"].(string); s != "" {
		return s
	}
	return "auto"
}

func ux25ToolDefaultOpen(mode, name string) bool {
	switch mode {
	case "always":
		return true
	case "never":
		return false
	}
	return name == "Edit" || name == "Write" || name == "Bash"
}
