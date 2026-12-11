// go-bridge(row-images): a Go turn's row that carries images, written in Go.
//
// Node's stream op stores such a row as
//
//	addMessage(persistUIMessageImages(truncateMessageForStorage(msg)))
//
// whose update branch is UPDATE chat_messages + syncGalleryImagesForMessage.
// Go now does the same itself (streamrow.go runs it in the row's
// transaction):
//
//   - persistUIMessageImages: an image file part whose url is a base64 data:
//     URL is written to gallery_cache as inline-<sha256[:16]>.<ext> (kept
//     when it exists) and its url becomes
//     http://localhost:<port>/api/gallery/cache/<name>; a flat tool image
//     output (tool-* / dynamic-tool, state unset or output-available,
//     image_base64 of 16+ chars) is written the same way and the output
//     becomes {...rest without image_base64, image_cache_file: <name>}
//     (externalizeToolImageBase64);
//   - syncGalleryImagesForMessage: the message's gallery_images rows are
//     deleted and, for an assistant message, one row is inserted per image
//     (image file parts and tool image outputs share one index), skipping a
//     hidden id (gallery_hidden, or created_at <= the Clear-all cutoff) but
//     still counting it; a gallery-cache url is sized from its file (a prior
//     row for the same path with dimensions is reused; a missing file keeps
//     the path with null dimensions); any other url has no metadata.
//
// Node keeps every row Go cannot reproduce exactly (prepareImageRow answers
// nil and the stream op runs as before):
//   - a data: file part whose mediaType is not image/png, image/jpeg,
//     image/jpg or image/gif (PDFs, audio, text-like and DOCX parts, webp:
//     isPersistableInlineFilePart, isTextLikeAttachment and image-size's
//     formats are Node's);
//   - a tool image whose mime_type (when it is an image/ type) is not one of
//     those four;
//   - base64 Go's strict decoder rejects (Buffer.from is lenient);
//   - a cache file Go cannot size (image-size reads more formats than
//     image.DecodeConfig) or whose name is not a plain file name;
//   - a snapshot jsonx does not round-trip byte for byte (lone surrogates);
//   - ALMA_NODE_ROW_IMAGES=1.
//
// One Node behaviour is not reproduced: persistInlineDataUrlToCache memoizes
// by the data URL's length + first and last 64 characters, so two different
// images that agree there map to the first one's file in Node. Go always
// writes the image's own content-addressed file.
package turns

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// rowImagesInGo reports whether Go writes a row with images (kill switch
// ALMA_NODE_ROW_IMAGES=1).
func rowImagesInGo() bool { return os.Getenv("ALMA_NODE_ROW_IMAGES") != "1" }

// rowImageExt is AttachmentImageExtensions for the image types Go both
// writes and sizes.
var rowImageExt = map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/jpg": "jpg", "image/gif": "gif"}

const galleryCacheMarker = "/api/gallery/cache/"

// galleryItem is one image syncGalleryImagesForMessage indexes.
type galleryItem struct {
	mediaType string
	filename  *string
	url       *string
}

// imageRow is a row's stored text and the gallery rows it syncs.
type imageRow struct {
	stored    []byte
	assistant bool
	items     []galleryItem
	cacheDir  string
}

// PersistUIMessageImages is persistUIMessageImages over a message's
// JSON.stringify text, for a row Go saves outside a turn's stream (S4a: the
// user row a turn begins with): the text to store, its images written to
// gallery_cache. ok=false: Node persists it (prepareImageRow's cases, and
// a message with base64 under ALMA_NODE_ROW_IMAGES=1).
func PersistUIMessageImages(norm []byte, dataDir string, publicPort int) ([]byte, bool) {
	if !rowImagesInGo() && bytes.Contains(norm, []byte("base64")) {
		return nil, false
	}
	row := (&Runner{DataDir: dataDir, PublicPort: publicPort}).prepareImageRow(norm)
	if row == nil {
		return nil, false
	}
	return row.stored, true
}

// RewriteImageRow is databaseService.updateMessageContent for a row whose
// image URLs getThread just pointed at the gallery cache (G376): the row
// (message, updatedAt) and its gallery rows, in tx. The text is unchanged,
// so the caller refreshes the FTS row after commit. ok=false: a shape Go
// leaves to Node (prepareImageRow's), before a write; the caller rolls back
// on an error.
func RewriteImageRow(ctx context.Context, tx *sql.Tx, dataDir string, publicPort int, threadID, id string, msg *jsonx.Object, updatedAt string) (bool, error) {
	norm := jsonx.Marshal(msg)
	img := (&Runner{DataDir: dataDir, PublicPort: publicPort}).prepareImageRow(norm)
	if img == nil || !bytes.Equal(img.stored, norm) {
		return false, nil
	}
	res, err := tx.ExecContext(ctx, `UPDATE chat_messages SET message = ?, updated_at = ? WHERE id = ?`, string(norm), updatedAt, id)
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return false, err
	}
	if err := img.syncGallery(ctx, tx, threadID, id); err != nil {
		if errors.Is(err, errGalleryToNode) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// prepareImageRow applies persistUIMessageImages to norm (the JSON.stringify
// text of the snapshot), writing the cache files, and lists the gallery
// images of the result. nil: Node writes the row.
func (r *Runner) prepareImageRow(norm []byte) *imageRow {
	if r.DataDir == "" || r.PublicPort <= 0 {
		return nil
	}
	v, err := jsonx.Parse(norm)
	if err != nil || !bytes.Equal(jsonx.Marshal(v), norm) {
		return nil
	}
	msg, ok := jsonx.AsObject(v)
	if !ok {
		return nil
	}
	parts, ok := msg.Val("parts").([]any)
	if !ok {
		return nil
	}
	row := &imageRow{cacheDir: filepath.Join(r.DataDir, "gallery_cache")}
	persist := func(b64, mediaType string) (string, bool) {
		ext, ok := rowImageExt[mediaType]
		if !ok {
			return "", false
		}
		buf, err := base64.StdEncoding.Strict().DecodeString(b64)
		if err != nil {
			return "", false
		}
		sum := sha256.Sum256(buf)
		name := "inline-" + hex.EncodeToString(sum[:])[:16] + "." + ext
		if err := writeCacheFile(row.cacheDir, name, buf); err != nil {
			return "", false
		}
		return name, true
	}
	for i, p := range parts {
		part, ok := jsonx.AsObject(p)
		if !ok {
			continue
		}
		typ, _ := part.Val("type").(string)
		if typ == "file" {
			url, _ := part.Val("url").(string)
			if !strings.HasPrefix(url, "data:") {
				continue
			}
			mt, isStr := part.Val("mediaType").(string)
			if !isStr {
				continue // not isPersistableInlineFilePart; the gallery skips it too
			}
			const marker = ";base64,"
			at := strings.Index(url, marker)
			if at < 0 {
				return nil
			}
			name, ok := persist(url[at+len(marker):], mt)
			if !ok {
				return nil
			}
			np := part.Clone()
			np.Set("url", "http://localhost:"+strconv.Itoa(r.PublicPort)+galleryCacheMarker+name)
			parts[i] = np
			continue
		}
		out := flatToolImageOutput(part)
		if out == nil {
			continue
		}
		b64, ok := out.Val("image_base64").(string)
		if !ok {
			continue
		}
		mt := "image/jpeg"
		if s, ok := out.Val("mime_type").(string); ok && strings.HasPrefix(s, "image/") {
			mt = s
		}
		name, ok := persist(b64, mt)
		if !ok {
			return nil
		}
		no := out.Clone()
		no.Delete("image_base64")
		no.Set("image_cache_file", name)
		np := part.Clone()
		np.Set("output", no)
		parts[i] = np
	}
	msg.Set("parts", parts)
	row.stored = jsonx.Marshal(msg)
	role, _ := msg.Val("role").(string)
	row.assistant = role == "assistant"
	if !row.assistant {
		return row
	}
	for _, p := range parts {
		part, ok := jsonx.AsObject(p)
		if !ok {
			continue
		}
		if typ, _ := part.Val("type").(string); typ == "file" {
			mt, ok := part.Val("mediaType").(string)
			if !ok || !strings.Contains(mt, "image") {
				continue
			}
			it := galleryItem{mediaType: mt}
			if s, ok := part.Val("filename").(string); ok {
				it.filename = &s
			}
			if s, ok := part.Val("url").(string); ok {
				if strings.HasPrefix(s, "data:") {
					return nil
				}
				it.url = &s
			}
			row.items = append(row.items, it)
			continue
		}
		it, ok := toolGalleryItem(part)
		if !ok {
			return nil
		}
		if it != nil {
			row.items = append(row.items, *it)
		}
	}
	return row
}

// flatToolImageOutput is rendererMessagePayload's getFlatToolImageOutput.
func flatToolImageOutput(part *jsonx.Object) *jsonx.Object {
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
	if jsLen(b64) >= 16 || cf != "" {
		return out
	}
	return nil
}

// toolGalleryItem is extractToolPartImage over a stored part (nil: no
// image). ok=false: a shape Go leaves to Node.
func toolGalleryItem(part *jsonx.Object) (*galleryItem, bool) {
	typ, ok := part.Val("type").(string)
	if !ok || !(strings.HasPrefix(typ, "tool-") || typ == "dynamic-tool") {
		return nil, true
	}
	if st, ok := part.Val("state").(string); ok && st != "output-available" {
		return nil, true
	}
	out, ok := jsonx.AsObject(part.Val("output"))
	if !ok {
		return nil, true
	}
	mt := "image/jpeg"
	if s, ok := out.Val("mime_type").(string); ok && strings.HasPrefix(s, "image/") {
		mt = s
	}
	it := &galleryItem{mediaType: mt}
	if in, ok := jsonx.AsObject(part.Val("input")); ok {
		if fp, ok := in.Val("file_path").(string); ok {
			base, ok := nodeBasename(fp)
			if !ok {
				return nil, false
			}
			it.filename = &base
		}
	}
	if b64, ok := out.Val("image_base64").(string); ok && jsLen(b64) >= 16 {
		return nil, false // a data: URL Node decodes; Go externalized every one it can
	}
	cf, ok := out.Val("image_cache_file").(string)
	if !ok {
		return nil, true
	}
	if base, ok := nodeBasename(cf); !ok || base != cf {
		if !ok {
			return nil, false
		}
		return nil, true
	}
	url := "http://localhost" + galleryCacheMarker + cf
	it.url = &url
	return it, true
}

// jsLen is a string's length in UTF-16 code units.
func jsLen(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// nodeBasename is Node's path.basename; ok=false where Go does not follow
// path.win32's rules (a drive or device prefix on Windows).
func nodeBasename(p string) (string, bool) {
	isSep := func(c byte) bool { return c == '/' }
	if runtime.GOOS == "windows" {
		if strings.Contains(p, ":") {
			return "", false
		}
		isSep = func(c byte) bool { return c == '/' || c == '\\' }
	}
	end := len(p)
	for end > 0 && isSep(p[end-1]) {
		end--
	}
	start := end
	for start > 0 && !isSep(p[start-1]) {
		start--
	}
	return p[start:end], true
}

// writeCacheFile writes a content-addressed cache file unless it exists.
func writeCacheFile(dir, name string, b []byte) error {
	p := filepath.Join(dir, name)
	if _, err := os.Stat(p); err == nil {
		return nil
	}
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o666)
}

var errGalleryToNode = errors.New("gallery row left to Node")

type priorGalleryRow struct {
	width, height sql.NullInt64
	aspect        sql.NullFloat64
	filePath      sql.NullString
}

type galleryMeta struct {
	width, height sql.NullInt64
	aspect        sql.NullFloat64
	filePath      sql.NullString
}

// syncGallery is syncGalleryImagesForMessage for the row id, in tx.
func (img *imageRow) syncGallery(ctx context.Context, tx *sql.Tx, threadID, id string) error {
	prior := map[string]priorGalleryRow{}
	if img.assistant {
		rows, err := tx.QueryContext(ctx, `SELECT id, width, height, aspect_ratio, file_path FROM gallery_images WHERE message_id = ?`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var gid string
			var p priorGalleryRow
			if err := rows.Scan(&gid, &p.width, &p.height, &p.aspect, &p.filePath); err != nil {
				rows.Close()
				return err
			}
			prior[gid] = p
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM gallery_images WHERE message_id = ?`, id); err != nil {
		return err
	}
	if !img.assistant {
		return nil
	}
	var title sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT title FROM chat_threads WHERE id = ?`, threadID).Scan(&title); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var createdAt string
	if err := tx.QueryRowContext(ctx, `SELECT created_at FROM chat_messages WHERE id = ?`, id).Scan(&createdAt); err != nil {
		return err
	}
	var cleared sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT value FROM gallery_cache_meta WHERE key = 'cleared_before'`).Scan(&cleared); err != nil {
		cleared = sql.NullString{}
	}
	for idx, it := range img.items {
		gid := id + "-" + strconv.Itoa(idx)
		if cleared.Valid && cleared.String != "" && createdAt <= cleared.String {
			continue
		}
		var one int
		switch err := tx.QueryRowContext(ctx, `SELECT 1 FROM gallery_hidden WHERE id = ?`, gid).Scan(&one); {
		case err == nil:
			continue
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		meta, err := img.metadata(it, prior[gid])
		if err != nil {
			return err
		}
		var filename sql.NullString
		if it.filename != nil {
			filename = sql.NullString{String: *it.filename, Valid: true}
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO gallery_images (id, message_id, thread_id, thread_title, part_index, media_type, filename, width, height, aspect_ratio, file_path, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			gid, id, threadID, title.String, idx, it.mediaType, filename, meta.width, meta.height, meta.aspect, meta.filePath, createdAt); err != nil {
			return err
		}
	}
	return nil
}

// metadata is computeImageMetadataForPart for a url that is not a data: URL.
func (img *imageRow) metadata(it galleryItem, prior priorGalleryRow) (galleryMeta, error) {
	var m galleryMeta
	if it.url == nil || *it.url == "" || it.mediaType == "" {
		return m, nil
	}
	url := *it.url
	at := strings.Index(url, galleryCacheMarker)
	if at < 0 {
		return m, nil // data: URLs never reach here (prepareImageRow)
	}
	name := url[at+len(galleryCacheMarker):]
	if cut := strings.IndexAny(name, "?#"); cut >= 0 {
		name = name[:cut]
	}
	if name == "" {
		return m, nil
	}
	if name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return m, errGalleryToNode
	}
	m.filePath = sql.NullString{String: filepath.Join(img.cacheDir, name), Valid: true}
	if prior.filePath.Valid && prior.filePath.String == m.filePath.String && prior.width.Valid && prior.height.Valid {
		m.width, m.height, m.aspect = prior.width, prior.height, prior.aspect
		return m, nil
	}
	b, err := os.ReadFile(m.filePath.String)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return m, nil
		}
		return m, errGalleryToNode
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return m, errGalleryToNode
	}
	if cfg.Width > 0 {
		m.width = sql.NullInt64{Int64: int64(cfg.Width), Valid: true}
	}
	if cfg.Height > 0 {
		m.height = sql.NullInt64{Int64: int64(cfg.Height), Valid: true}
	}
	if m.width.Valid && m.height.Valid {
		m.aspect = sql.NullFloat64{Float64: float64(cfg.Height) / float64(cfg.Width), Valid: true}
	}
	return m, nil
}
