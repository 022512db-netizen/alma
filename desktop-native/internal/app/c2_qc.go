package app

import "github.com/egoist/mygo"

// c2QcFilters is QuickChat's PromptInputFileUpload
// accept="image/*,.pdf,.doc,.docx,.txt,.md,.json,.csv": the open panel
// offers only those; the main composer takes anything (nil).
func c2QcFilters(a *App) []mygo.FileFilter {
	if !a.qw.quick {
		return nil
	}
	return []mygo.FileFilter{{
		Name: "Images and documents",
		Extensions: []string{
			"png", "jpg", "jpeg", "gif", "webp", "heic", "heif", "bmp", "tif", "tiff", "svg", "avif", "ico",
			"pdf", "doc", "docx", "txt", "md", "json", "csv",
		},
	}}
}

// c2QcPlaceholder is QuickChat's textarea placeholder before the chat's
// own: no models configured, or none picked. Empty otherwise, and always
// outside Quick Chat.
func (a *App) c2QcPlaceholder() string {
	if !a.qw.quick {
		return ""
	}
	if len(a.models) == 0 {
		return "No models available. Please configure providers first."
	}
	if a.pickModel() == "" {
		return "Please select a model first..."
	}
	return ""
}
