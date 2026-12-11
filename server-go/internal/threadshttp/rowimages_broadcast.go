package threadshttp

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/turnprep"
)

// imageRowForBroadcast is enrichMessageForBroadcast(extractAndPersistImages(
// row))'s image half for a re-read row (rereadForBroadcast's, the version
// fields already set), changed in place.
//
// extractAndPersistImages must leave the row as it is, as it does for a row
// Go's stream op stored (persistUIMessageImages already moved its images to
// gallery_cache): every image file part points at this server's gallery
// cache URL or has neither a gallery file nor a data: URL, no other file
// part carries a data: URL (but a text-like or DOCX one, which stays
// inline), and no tool output still carries image_base64.
// Any row it would rewrite, or a shape it would throw on, is Node's (false).
//
// slimMessageImagesForRenderer then replaces each flat tool image output
// (tool-* / dynamic-tool, state unset or output-available, image_base64 of
// 16+ characters or a non-empty image_cache_file) whose gallery row
// `${id}-${imageIndex}` has a file on disk with {...rest without
// image_base64 and image_cache_file, image_url}; image file parts only
// count toward the index.
func (s *Service) imageRowForBroadcast(tx dbtx, row *jsonx.Object) bool {
	return s.imageRowWhy(tx, row) == ""
}

// imageRowWhy is imageRowForBroadcast saying why a row is Node's: a fixed
// phrase for the wake reason (G375b), "" when Go answers it.
func (s *Service) imageRowWhy(tx dbtx, row *jsonx.Object) string {
	return s.imageRowPass(tx, row, nil)
}

// imageRowPass is imageRowWhy; with fix set (getThread in a write
// transaction, G376) an image file part whose gallery row has a file on disk
// but whose url is not this server's gallery cache URL (a stale port, or a
// data: URL already cached) is rewritten to that URL as
// extractAndPersistImages does, and fix persists the message
// (updateMessageContent) before the renderer pass.
func (s *Service) imageRowPass(tx dbtx, row *jsonx.Object, fix func(id string, msg *jsonx.Object) error) string {
	if s.PublicPort == 0 {
		return "no public port"
	}
	id, _ := row.Val("id").(string)
	msg, ok := jsonx.AsObject(row.Val("message"))
	if id == "" || !ok {
		return "row shape"
	}
	list, ok := msg.Val("parts").([]any)
	if !ok {
		return "parts not a list"
	}
	// ensureGalleryCacheReady rebuilds a cache of another schema first.
	var version string
	if err := tx.QueryRow(`SELECT value FROM gallery_cache_meta WHERE key = 'schema_version'`).Scan(&version); err != nil || version != "2" {
		return "gallery cache schema"
	}
	galleryFile := func(n int) (string, bool, error) {
		var fp sql.NullString
		err := tx.QueryRow(`SELECT file_path FROM gallery_images WHERE id = ?`, id+"-"+strconv.Itoa(n)).Scan(&fp)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return "", false, nil
		case err != nil:
			return "", false, err
		case !fp.Valid || fp.String == "":
			return "", false, nil
		}
		if _, err := os.Stat(fp.String); err != nil {
			return "", false, nil
		}
		return fp.String, true, nil
	}
	marker := "localhost:" + strconv.Itoa(s.PublicPort) + "/api/gallery/cache/"

	// extractAndPersistImages: nothing to rewrite.
	imageIndex := 0
	rewritten := false
	for i, p := range list {
		po, ok := jsonx.AsObject(p)
		if !ok {
			return "part not an object"
		}
		if po.Val("type") == "file" {
			mt, mtOK := po.Val("mediaType").(string)
			if !mtOK && po.Val("mediaType") != nil {
				return "file part mediaType"
			}
			url, urlOK := po.Val("url").(string)
			if !urlOK && po.Val("url") != nil {
				return "file part url"
			}
			switch {
			case strings.Contains(mt, "image"):
				// slimMessageImagesForRenderer counts image/ types only.
				if !strings.HasPrefix(mt, "image/") {
					return "image mediaType"
				}
				n := imageIndex
				imageIndex++
				if strings.Contains(url, marker) {
					continue
				}
				fp, has, err := galleryFile(n)
				if err != nil {
					return "gallery row read"
				}
				if has {
					if fix == nil {
						return staleGalleryWhy // a gallery file at another port
					}
					np := po.Clone()
					np.Set("url", "http://"+marker+filepath.Base(fp))
					list[i] = np
					rewritten = true
					continue
				}
				if strings.HasPrefix(url, "data:") {
					return "image data URL"
				}
			case mtOK && strings.HasPrefix(url, "data:"):
				// isPersistableInlineFilePart: text-like and DOCX parts
				// stay inline (processFilePartsToText reads them).
				name, nameOK := po.Val("filename").(string)
				if !nameOK && po.Val("filename") != nil {
					return "file part filename"
				}
				if !inlineStays(mt, name) {
					return "inline file part"
				}
			}
			continue
		}
		if out := flatToolImage(po); out != nil {
			if _, ok := out.Val("image_base64").(string); ok {
				return "tool image base64"
			}
		}
	}

	if rewritten {
		msg.Set("parts", list)
		if err := fix(id, msg); err != nil {
			return "gallery URL rewrite"
		}
	}

	// slimMessageImagesForRenderer.
	imageIndex = 0
	for _, p := range list {
		po, _ := jsonx.AsObject(p)
		if mt, ok := po.Val("mediaType").(string); po.Val("type") == "file" && ok && strings.HasPrefix(mt, "image/") {
			imageIndex++
			continue
		}
		out := flatToolImage(po)
		if out == nil {
			continue
		}
		n := imageIndex
		imageIndex++
		fp, has, err := galleryFile(n)
		if err != nil {
			return "gallery row read"
		}
		if !has {
			continue
		}
		slim := out.Clone()
		slim.Delete("image_base64")
		slim.Delete("image_cache_file")
		slim.Set("image_url", "http://"+marker+filepath.Base(fp))
		po.Set("output", slim)
	}
	return ""
}

// inlineStays reports whether extractAndPersistImages leaves a non-image
// data: file part inline: a text-like attachment or a DOCX
// (isPersistableInlineFilePart is false). Kill switch
// ALMA_NODE_INLINE_TEXT_PARTS=1 hands every such row to Node again.
func inlineStays(mediaType, filename string) bool {
	if os.Getenv("ALMA_NODE_INLINE_TEXT_PARTS") == "1" {
		return false
	}
	mt := strings.ToLower(mediaType)
	return turnprep.IsTextLikeAttachment(mt, filename) || mt == "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
}

// flatToolImage is rendererMessagePayload's getFlatToolImageOutput.
func flatToolImage(part *jsonx.Object) *jsonx.Object {
	typ, ok := part.Val("type").(string)
	if !ok || !(strings.HasPrefix(typ, "tool-") || typ == "dynamic-tool") {
		return nil
	}
	if st, ok := part.Val("state").(string); ok && st != "output-available" {
		return nil
	}
	out, ok := jsonx.AsObject(part.Val("output"))
	if !ok {
		return nil
	}
	b64, _ := out.Val("image_base64").(string)
	cf, _ := out.Val("image_cache_file").(string)
	if utf16Len(b64) >= 16 || cf != "" {
		return out
	}
	return nil
}
