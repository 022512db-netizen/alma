package app

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// hdcPrefDel is localStorage.removeItem for the artifacts prefs file: an
// empty draft is deleted, as origin's saveDraft does, not kept as "".
func hdcPrefDel(key string) {
	artPrefsMu.Lock()
	m := artPrefsLoad()
	if _, ok := m[key]; !ok {
		artPrefsMu.Unlock()
		return
	}
	delete(m, key)
	all, _ := json.Marshal(artPrefsData)
	artPrefsMu.Unlock()
	p := artPrefsPath()
	if p == "" {
		return
	}
	go func() {
		artPrefsMu.Lock()
		defer artPrefsMu.Unlock()
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, all, 0o644)
	}()
}
