// Package contextimages is electron/contextImages.ts: the images in a
// thread's context, and the ones the user took out of it (Discord:
// flydreamu2).
//
// The context-usage popover lists every image the next request would carry
// (the user's attachments and the images tools brought in: screenshots,
// Read, browsers), and each can be taken out or put back. Taking one out
// changes only what the model is sent: the conversation keeps showing it.
// The set is the thread's metadata.contextImageExclusions, by image key:
//
//   - a file part whose URL is a gallery-cache file, or a tool's
//     image_cache_file: the cache file name (a hash of the bytes, so the
//     same image has the same key wherever it is);
//   - anything else (a data: URL, a remote URL, a tool's inline base64):
//     "h:" and a hash of it.
package contextimages

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

const (
	cacheMarker = "/api/gallery/cache/"
	// MaxExclusions is MAX_CONTEXT_IMAGE_EXCLUSIONS.
	MaxExclusions = 2000
	// RemovedNote is REMOVED_IMAGE_NOTE.
	RemovedNote = "[Image removed from the context by the user]"
)

// Image is a ContextImage; an empty optional field is left out.
type Image struct {
	Key       string
	MessageID any // message.id (nil: none)
	Role      string
	Source    string // "attachment" or "tool"
	ToolName  string
	URL       string
	MediaType string
}

// Object is the image as JSON, excluded last ({ ...image, excluded }).
func (i Image) Object(excluded bool) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("key", i.Key)
	if i.MessageID != nil {
		o.Set("messageId", i.MessageID)
	}
	o.Set("role", i.Role)
	o.Set("source", i.Source)
	if i.ToolName != "" {
		o.Set("toolName", i.ToolName)
	}
	if i.URL != "" {
		o.Set("url", i.URL)
	}
	if i.MediaType != "" {
		o.Set("mediaType", i.MediaType)
	}
	o.Set("excluded", excluded)
	return o
}

// Message is the part of a UIMessage the list reads.
type Message struct {
	ID    any
	Role  string
	Parts []any
}

func hashKey(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "h:" + hex.EncodeToString(sum[:])[:16]
}

func len16(s string) int { return len(utf16.Encode([]rune(s))) }

func cacheName(url string) string {
	i := strings.Index(url, cacheMarker)
	if i < 0 {
		return ""
	}
	name := url[i+len(cacheMarker):]
	if j := strings.IndexAny(name, "?#"); j >= 0 {
		name = name[:j]
	}
	if strings.Contains(name, "/") {
		return ""
	}
	return name
}

func str(o *jsonx.Object, k string) (string, bool) {
	s, ok := o.Val(k).(string)
	return s, ok
}

// imageFileURL is the URL of an image file part ("", false for others).
func imageFileURL(part *jsonx.Object) (string, bool) {
	if t, _ := str(part, "type"); t != "file" {
		return "", false
	}
	mt, ok := str(part, "mediaType")
	if !ok || !strings.HasPrefix(mt, "image/") {
		return "", false
	}
	return str(part, "url")
}

func toolNameOf(part *jsonx.Object) (string, bool) {
	t, ok := str(part, "type")
	if !ok {
		return "", false
	}
	if t == "dynamic-tool" {
		return str(part, "toolName")
	}
	if strings.HasPrefix(t, "tool-") {
		return t[len("tool-"):], true
	}
	return "", false
}

// toolImageOutput is a finished tool part's output when it carries an
// image (a cache file or inline base64).
func toolImageOutput(part *jsonx.Object) *jsonx.Object {
	if _, ok := toolNameOf(part); !ok {
		return nil
	}
	if st, ok := str(part, "state"); ok && st != "output-available" {
		return nil
	}
	out, ok := jsonx.AsObject(part.Val("output"))
	if !ok {
		return nil
	}
	file, _ := str(out, "image_cache_file")
	b64, isStr := str(out, "image_base64")
	if file != "" || (isStr && len16(b64) >= 16) {
		return out
	}
	return nil
}

func fileKey(url string) string {
	if name := cacheName(url); name != "" {
		return name
	}
	return hashKey(url)
}

func toolKey(out *jsonx.Object) string {
	if file, _ := str(out, "image_cache_file"); file != "" {
		return file
	}
	b64, _ := str(out, "image_base64")
	return hashKey(b64)
}

func removedToolImageText(out *jsonx.Object) string {
	var lines []string
	if c, ok := str(out, "content"); ok && jsonx.TrimJS(c) != "" {
		lines = append(lines, jsonx.TrimJS(c))
	}
	title, _ := str(out, "title")
	url, _ := str(out, "url")
	if title != "" || url != "" {
		var bits []string
		if title != "" {
			bits = append(bits, title)
		}
		if url != "" {
			bits = append(bits, "("+url+")")
		}
		lines = append(lines, strings.Join(bits, " "))
	}
	if p, _ := str(out, "full_image_path"); p != "" {
		lines = append(lines, "Saved at: "+p)
	}
	lines = append(lines, RemovedNote)
	return strings.Join(lines, "\n")
}

func isHTTP(url string) bool {
	return strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://")
}

// List is listContextImages: every image in these messages, oldest first,
// one row per occurrence.
func List(messages []Message) []Image {
	var images []Image
	for _, m := range messages {
		for _, v := range m.Parts {
			part, ok := jsonx.AsObject(v)
			if !ok {
				continue
			}
			if url, ok := imageFileURL(part); ok {
				img := Image{Key: fileKey(url), MessageID: m.ID, Role: m.Role, Source: "attachment"}
				img.MediaType, _ = str(part, "mediaType")
				if name := cacheName(url); name != "" {
					img.URL = cacheMarker + name
				} else if isHTTP(url) {
					img.URL = url
				}
				images = append(images, img)
				continue
			}
			out := toolImageOutput(part)
			if out == nil {
				continue
			}
			img := Image{Key: toolKey(out), MessageID: m.ID, Role: m.Role, Source: "tool"}
			img.ToolName, _ = toolNameOf(part)
			if file, _ := str(out, "image_cache_file"); file != "" {
				img.URL = cacheMarker + file
			}
			img.MediaType, _ = str(out, "mime_type")
			images = append(images, img)
		}
	}
	return images
}

// Latest is the route's list: one row per image, at its latest place,
// oldest first.
func Latest(images []Image) []Image {
	last := map[string]int{}
	for i, img := range images {
		last[img.Key] = i
	}
	var out []Image
	for i, img := range images {
		if last[img.Key] == i {
			out = append(out, img)
		}
	}
	return out
}

// Exclusions is contextImageExclusions: the set in a thread's metadata (an
// object, or the raw JSON a row keeps).
func Exclusions(metadata any) map[string]bool {
	var list any
	switch m := metadata.(type) {
	case *jsonx.Object:
		if m != nil {
			list = m.Val("contextImageExclusions")
		}
	case jsonx.Raw:
		list, _ = jsonx.RawField(m, "contextImageExclusions")
	}
	set := map[string]bool{}
	if arr, ok := list.([]any); ok {
		for _, k := range arr {
			if s, ok := k.(string); ok {
				set[s] = true
			}
		}
	}
	return set
}

// ExclusionsSlice returns the deduplicated list of excluded keys from a
// thread's metadata, preserving order.
func ExclusionsSlice(metadata any) []string {
	var list any
	switch m := metadata.(type) {
	case *jsonx.Object:
		if m != nil {
			list = m.Val("contextImageExclusions")
		}
	case jsonx.Raw:
		list, _ = jsonx.RawField(m, "contextImageExclusions")
	}
	out := []string{}
	seen := map[string]bool{}
	if arr, ok := list.([]any); ok {
		for _, k := range arr {
			if s, ok := k.(string); ok && !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

// UsageBaseline reads metadata.contextImageExclusionsBaseline: the assistant
// message id whose stored usage was measured under `excluded`.
func UsageBaseline(metadata any) (messageID string, excluded map[string]bool, ok bool) {
	var raw any
	switch m := metadata.(type) {
	case *jsonx.Object:
		if m != nil {
			raw = m.Val("contextImageExclusionsBaseline")
		}
	case jsonx.Raw:
		raw, _ = jsonx.RawField(m, "contextImageExclusionsBaseline")
	}
	obj, isObj := jsonx.AsObject(raw)
	if !isObj || obj == nil {
		return "", nil, false
	}
	id, isStr := obj.Val("messageId").(string)
	if !isStr || id == "" {
		return "", nil, false
	}
	set := map[string]bool{}
	if arr, ok := obj.Val("excluded").([]any); ok {
		for _, k := range arr {
			if s, ok := k.(string); ok {
				set[s] = true
			}
		}
	}
	return id, set, true
}

// Delta returns the net change in included image occurrences between
// baselineExcluded and currentExcluded across messages (negative when images
// were removed).
func Delta(messages []Message, baselineExcluded, currentExcluded map[string]bool) int {
	delta := 0
	for _, img := range List(messages) {
		wasIn := !baselineExcluded[img.Key]
		nowIn := !currentExcluded[img.Key]
		if wasIn != nowIn {
			if nowIn {
				delta++
			} else {
				delta--
			}
		}
	}
	return delta
}

// WithoutParts replaces excluded image parts in a single parts slice.
// Returns parts unchanged when nothing is excluded.
func WithoutParts(parts []any, excluded map[string]bool) []any {
	if len(excluded) == 0 || len(parts) == 0 {
		return parts
	}
	var next []any
	for j, pv := range parts {
		part, ok := jsonx.AsObject(pv)
		if !ok {
			continue
		}
		var repl *jsonx.Object
		if url, ok := imageFileURL(part); ok && excluded[fileKey(url)] {
			repl = jsonx.NewObject()
			repl.Set("type", "text")
			repl.Set("text", RemovedNote)
		} else if out := toolImageOutput(part); out != nil && excluded[toolKey(out)] {
			// Every image tool's toModelOutput reads a string output as
			// plain text, so the model gets the tool's own words and the
			// note, never a "Screenshot failed" for a missing payload.
			repl = part.Clone()
			repl.Set("output", removedToolImageText(out))
		}
		if repl == nil {
			continue
		}
		if next == nil {
			next = append([]any(nil), parts...)
		}
		next[j] = repl
	}
	if next == nil {
		return parts
	}
	return next
}

// Sanitize is sanitizeExclusions: a client's list cleaned (strings, short,
// unique, bounded); ok=false when it is not a list.
func Sanitize(input any) ([]string, bool) {
	arr, ok := input.([]any)
	if !ok {
		return nil, false
	}
	out := []string{}
	seen := map[string]bool{}
	for _, v := range arr {
		k, ok := v.(string)
		if !ok || k == "" || len16(k) > 200 {
			continue
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
		if len(out) >= MaxExclusions {
			break
		}
	}
	return out, true
}

// Without is withoutExcludedContextImages: the messages as the model should
// see them. An excluded attachment becomes a short note, an excluded tool
// image leaves the tool's other output and a note. The same slice comes
// back when nothing is excluded; a changed message is a copy.
func Without(messages []any, excluded map[string]bool) []any {
	if len(excluded) == 0 {
		return messages
	}
	var result []any
	for i, mv := range messages {
		m, ok := jsonx.AsObject(mv)
		if !ok {
			continue
		}
		parts, ok := m.Val("parts").([]any)
		if !ok {
			continue
		}
		next := WithoutParts(parts, excluded)
		if len(next) == 0 || &next[0] == &parts[0] {
			continue
		}
		if result == nil {
			result = append([]any(nil), messages...)
		}
		c := m.Clone()
		c.Set("parts", next)
		result[i] = c
	}
	if result == nil {
		return messages
	}
	return result
}
