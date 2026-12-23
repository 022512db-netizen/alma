package web

import "strings"

// pastedImage reports whether the one file of a paste is an image copied
// as such (a screenshot, "Copy Image"), which browsers name image.png,
// and not an image's file copied in a file manager, whose name comes as
// the text beside it.
func pastedImage(name, mime, text string) bool {
	return strings.HasPrefix(mime, "image/") && strings.HasPrefix(name, "image.") && text != name
}
