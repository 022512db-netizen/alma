//go:build contract

package contract

import (
	"encoding/base64"
	"testing"
)

var mcGalleryImageShape = obj{
	"id": "string", "messageId": "string", "threadId": "string", "threadTitle": "string|null",
	"partIndex": "number", "mediaType": "string|null", "filename": "string|null",
	"width": "number|null", "height": "number|null", "aspectRatio": "number|null",
	"filePath": "string|null", "createdAt": "any", "url?": "string",
}

// TestGalleryImageByID reads images out of an imported message through the
// fallback parser: imported messages are not synced into the gallery index,
// so the lookup walks the stored parts (file parts and tool results with an
// inline image share one index space).
func TestGalleryImageByID(t *testing.T) {
	c := newClient(t)
	tid := mcToken("ctgal")
	uid, aid := tid+"u", tid+"a"
	b64 := base64.StdEncoding.EncodeToString(mcPNG)
	mcImportThread(t, c, map[string]any{"id": tid, "messages": []any{
		mcMsg(uid, "", "user", mcText("draw")),
		mcMsg(aid, uid, "assistant",
			mcText("here"),
			map[string]any{"type": "file", "mediaType": "image/png", "url": "https://example.invalid/ct.png"},
			map[string]any{"type": "file", "mediaType": "application/pdf", "url": "https://example.invalid/ct.pdf"},
			map[string]any{"type": "tool-Read", "toolCallId": "call1", "state": "output-available", "input": map[string]any{},
				"output": map[string]any{"image_base64": b64, "mime_type": "image/png"}},
			map[string]any{"type": "tool-Read", "toolCallId": "call2", "state": "output-available", "input": map[string]any{},
				"output": map[string]any{"image_base64": b64, "mime_type": "text/plain"}},
		),
	}})

	// route: GET /api/gallery/images/:id
	assertShape(t, "file part image", c.get("/api/gallery/images/"+aid+"-0").Want(200).Obj(), obj{"url": "https://example.invalid/ct.png"})
	assertShape(t, "tool image", c.get("/api/gallery/images/"+aid+"-1").Want(200).Obj(), obj{"url": "data:image/png;base64," + b64})
	// A non-image mime_type falls back to image/jpeg.
	assertShape(t, "tool image, bad mime", c.get("/api/gallery/images/"+aid+"-2").Want(200).Obj(), obj{"url": "data:image/jpeg;base64," + b64})
	assertShape(t, "index past the images", c.get("/api/gallery/images/"+aid+"-3").Want(404).Obj(), obj{"error": "Image not found"})
	assertShape(t, "message without images", c.get("/api/gallery/images/"+uid+"-0").Want(404).Obj(), obj{"error": "Image not found"})
	assertShape(t, "no dash", c.get("/api/gallery/images/nodash").Want(400).Obj(), obj{"error": "Invalid image id format"})
	assertShape(t, "bad index", c.get("/api/gallery/images/"+aid+"-x").Want(400).Obj(), obj{"error": "Invalid part index"})
	assertShape(t, "unknown message", c.get("/api/gallery/images/"+mcToken("nomsg")+"-0").Want(404).Obj(), obj{"error": "Message not found"})
}

// TestGalleryImagesList: the legacy (array) and paginated forms. Only chat
// turns sync the gallery index, so the list content is whatever exists; the
// test checks shapes and pagination arithmetic.
func TestGalleryImagesList(t *testing.T) {
	c := newClient(t)
	// route: GET /api/gallery/images
	all := c.get("/api/gallery/images").Want(200).Arr()
	assertShape(t, "gallery list", all, arr{mcGalleryImageShape})

	page := c.get("/api/gallery/images?limit=1&offset=0").Want(200).Obj()
	assertShape(t, "gallery page", page, obj{"images": arr{mcGalleryImageShape}, "total": "number", "hasMore": "bool"})
	total := page["total"].(float64)
	n := float64(len(page["images"].([]any)))
	if n > 1 || page["hasMore"] != (total > n) {
		t.Fatalf("gallery page: %d images, total %v, hasMore %v", int(n), total, page["hasMore"])
	}
	far := c.get("/api/gallery/images?limit=5&offset=100000").Want(200).Obj()
	if len(far["images"].([]any)) != 0 || far["hasMore"] != false {
		t.Fatalf("gallery page past the end: %v", far)
	}
}

// TestGalleryRemove: removing one image (an unknown id is a no-op) and
// clearing the Gallery; conversations keep their images either way.
func TestGalleryRemove(t *testing.T) {
	c := newClient(t)
	// route: DELETE /api/gallery/images/:id
	assertShape(t, "remove unknown", c.del("/api/gallery/images/"+mcToken("nogal")+"-0").Want(200).Obj(), obj{"success": true, "removed": false})
	// route: DELETE /api/gallery/images
	assertShape(t, "clear", c.del("/api/gallery/images").Want(200).Obj(), obj{"success": true, "deleted": "number"})
}
