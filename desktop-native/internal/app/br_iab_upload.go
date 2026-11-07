package app

// `alma iab upload`: IabManager.uploadFiles. WebView2 takes the same
// DOM.querySelector + DOM.setFileInputFiles Electron sends. On WebKit the
// files are read here and handed to the page in chunks, then set on the
// <input type=file> through a DataTransfer (what a drop or the file
// chooser leaves in input.files), followed by the input and change events
// the chooser fires.

import (
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"os"
	"path/filepath"
)

const (
	brIabUpChunk = 3 << 20 // base64 bytes per page call
	brIabUpMax   = 200 << 20
)

// brIabUploadFiles reads /api/iab/upload's files (or file).
func brIabUploadFiles(body map[string]any) []string {
	var files []string
	if arr, ok := body["files"].([]any); ok {
		for _, f := range arr {
			files = append(files, fmt.Sprint(f))
		}
		return files
	}
	if f, ok := body["file"]; ok && f != nil && f != "" {
		files = append(files, fmt.Sprint(f))
	}
	return files
}

// brIabUpload answers /api/iab/upload.
func brIabUpload(p brIabPage, selector string, files []string) (int, any) {
	abs := make([]string, 0, len(files))
	for _, f := range files {
		a, err := filepath.Abs(f)
		if err != nil {
			return brIabFail(err)
		}
		abs = append(abs, a)
	}
	for _, f := range abs {
		if st, err := os.Stat(f); err != nil || st.IsDir() {
			return brIabFail(fmt.Errorf("File not found: %s", f))
		}
	}
	noMatch := fmt.Errorf("No element matches %s (expected an <input type=\"file\">)", selector)
	if brIabHasCDP(p) {
		_, _ = brIabSend(p, "DOM.enable", nil)
		doc, err := brIabSend(p, "DOM.getDocument", map[string]any{"depth": 0})
		if err != nil {
			return brIabFail(err)
		}
		root, _ := doc["root"].(map[string]any)
		rootID, _ := root["nodeId"].(float64)
		if rootID == 0 {
			return brIabFail(errors.New("no document"))
		}
		found, err := brIabSend(p, "DOM.querySelector", map[string]any{"nodeId": rootID, "selector": selector})
		if err != nil {
			return brIabFail(err)
		}
		nodeID, _ := found["nodeId"].(float64)
		if nodeID == 0 {
			return brIabFail(noMatch)
		}
		if _, err := brIabSend(p, "DOM.setFileInputFiles", map[string]any{"files": abs, "nodeId": nodeID}); err != nil {
			return brIabFail(err)
		}
		return brIabOK(map[string]any{"files": abs})
	}
	sel := brIabJS(selector)
	v, err := brIabEval(p, `(() => { const el = document.querySelector(`+sel+`); if (!el) return 'none'; if (!(el instanceof HTMLInputElement) || el.type !== 'file') return 'notfile'; window.__almaIabUp = []; return 'ok'; })()`)
	if err != nil {
		return brIabFail(err)
	}
	switch v {
	case "none":
		return brIabFail(noMatch)
	case "notfile":
		return brIabFail(errors.New("Node is not a file input element"))
	}
	total := 0
	var meta []map[string]any
	for i, f := range abs {
		data, err := os.ReadFile(f)
		if err != nil {
			return brIabFail(fmt.Errorf("File not found: %s", f))
		}
		if total += len(data); total > brIabUpMax {
			return brIabFail(fmt.Errorf("Files too large to upload (over %d MB)", brIabUpMax>>20))
		}
		enc := base64.StdEncoding.EncodeToString(data)
		for off := 0; off == 0 || off < len(enc); off += brIabUpChunk {
			end := min(off+brIabUpChunk, len(enc))
			if _, err := brIabEval(p, fmt.Sprintf(`((window.__almaIabUp[%d] = window.__almaIabUp[%d] || []).push(%s), true)`, i, i, brIabJS(enc[off:end]))); err != nil {
				return brIabFail(err)
			}
		}
		st, _ := os.Stat(f)
		ct := mime.TypeByExtension(filepath.Ext(f))
		meta = append(meta, map[string]any{"name": filepath.Base(f), "type": ct, "mtime": st.ModTime().UnixMilli()})
	}
	v, err = brIabEval(p, `(() => {
  const el = document.querySelector(`+sel+`);
  const chunks = window.__almaIabUp || []; delete window.__almaIabUp;
  if (!el) return 'none';
  const dt = new DataTransfer();
  `+brIabJS(meta)+`.forEach((m, i) => {
    const parts = (chunks[i] || []).map(c => { const s = atob(c); const u = new Uint8Array(s.length); for (let j = 0; j < s.length; j++) u[j] = s.charCodeAt(j); return u; });
    dt.items.add(new File(parts, m.name, { type: m.type, lastModified: m.mtime }));
  });
  el.files = dt.files;
  el.dispatchEvent(new Event('input', { bubbles: true, composed: true }));
  el.dispatchEvent(new Event('change', { bubbles: true }));
  return 'ok';
})()`)
	if err != nil {
		return brIabFail(err)
	}
	if v == "none" {
		return brIabFail(noMatch)
	}
	return brIabOK(map[string]any{"files": abs})
}
