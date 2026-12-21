package macnotify

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
)

// The apps (with their chats) a watcher has seen, kept on disk so the
// settings list survives a restart. Linux's D-Bus watcher has no history to
// seed the list from, so every update left it empty, with no app or chat
// to switch off (Discord: tangcuyu).

type seenFileApp struct {
	BundleID string         `json:"bundleId"`
	App      string         `json:"app"`
	Count    int            `json:"count"`
	LastAt   string         `json:"lastAt"`
	Chats    []seenFileChat `json:"chats,omitempty"`
}

type seenFileChat struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// seenFileCap is how many apps the file keeps (the most recent).
const seenFileCap = 60

// LoadSeen is the apps saved at path, in their saved order; none when path
// is "" or the file is missing or unreadable.
func LoadSeen(path string) []SeenApp {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var raw []seenFileApp
	if json.Unmarshal(data, &raw) != nil {
		return nil
	}
	out := make([]SeenApp, 0, len(raw))
	seen := map[string]bool{}
	for _, a := range raw {
		if a.BundleID == "" || seen[a.BundleID] {
			continue
		}
		seen[a.BundleID] = true
		e := SeenApp{BundleID: a.BundleID, App: a.App, Count: max(a.Count, 0), LastAt: a.LastAt}
		if e.App == "" {
			e.App = a.BundleID
		}
		for _, c := range a.Chats {
			if c.Name != "" && len(e.Chats) < seenChatCap {
				e.Chats = append(e.Chats, SeenChat{Name: c.Name, Count: max(c.Count, 0)})
			}
		}
		out = append(out, e)
	}
	return out
}

// SaveSeen writes apps to path (the most recent seenFileCap), replacing the
// file in one step.
func SaveSeen(path string, apps []SeenApp) error {
	if path == "" {
		return nil
	}
	if len(apps) > seenFileCap {
		apps = append([]SeenApp(nil), apps...)
		sort.SliceStable(apps, func(i, j int) bool { return apps[i].LastAt > apps[j].LastAt })
		apps = apps[:seenFileCap]
	}
	raw := make([]seenFileApp, 0, len(apps))
	for _, a := range apps {
		e := seenFileApp{BundleID: a.BundleID, App: a.App, Count: a.Count, LastAt: a.LastAt}
		for _, c := range a.Chats {
			e.Chats = append(e.Chats, seenFileChat{Name: c.Name, Count: c.Count})
		}
		raw = append(raw, e)
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
