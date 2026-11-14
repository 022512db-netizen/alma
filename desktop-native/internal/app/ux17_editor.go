package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Open in editor, after T3Code's editor.openFavorite: ⌘O opens the open
// chat's workspace in the editor chosen in Settings → General → Coding
// Agent, the first one found on this computer until one is chosen. The
// file manager is always there to fall back on.

// edApp is an editor: its macOS app name and its command elsewhere.
type edApp struct{ id, name, mac, cli string }

var edApps = []edApp{
	{"cursor", "Cursor", "Cursor", "cursor"},
	{"vscode", "VS Code", "Visual Studio Code", "code"},
	{"zed", "Zed", "Zed", "zed"},
	{"windsurf", "Windsurf", "Windsurf", "windsurf"},
	{"vscode-insiders", "VS Code Insiders", "Visual Studio Code - Insiders", "code-insiders"},
	{"sublime", "Sublime Text", "Sublime Text", "subl"},
	{"xcode", "Xcode", "Xcode", ""},
}

const (
	edFiles = "files" // the file manager
	edPref  = "editor.favorite"
)

func edFilesName() string {
	switch runtime.GOOS {
	case "darwin":
		return "Finder"
	case "windows":
		return "File Explorer"
	}
	return "Files"
}

var (
	edMu    sync.Mutex
	edFound []edApp
	edDone  bool
)

// edDetect finds the editors on this computer, once (tests replace it).
var edDetect = func() []edApp {
	edMu.Lock()
	defer edMu.Unlock()
	if edDone {
		return edFound
	}
	edDone = true
	home, _ := os.UserHomeDir()
	for _, e := range edApps {
		if runtime.GOOS == "darwin" {
			for _, dir := range []string{"/Applications", filepath.Join(home, "Applications")} {
				if _, err := os.Stat(filepath.Join(dir, e.mac+".app")); err == nil {
					edFound = append(edFound, e)
					break
				}
			}
		} else if e.cli != "" {
			if _, err := exec.LookPath(e.cli); err == nil {
				edFound = append(edFound, e)
			}
		}
	}
	return edFound
}

// edRun starts a program and leaves it running (tests replace it).
var edRun = func(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// edFavorite is the chosen editor if it is still here, else the first
// one found, else the file manager.
func (a *App) edFavorite() (id, name string) {
	found := edDetect()
	var want string
	artPrefGet(edPref, &want)
	for _, e := range found {
		if e.id == want {
			return e.id, e.name
		}
	}
	if want != edFiles && len(found) > 0 {
		return found[0].id, found[0].name
	}
	return edFiles, edFilesName()
}

// edOptions are the choices for Settings: the editors found, then the
// file manager.
func edOptions() []selOpt {
	var out []selOpt
	for _, e := range edDetect() {
		out = append(out, selOpt{e.id, e.name})
	}
	return append(out, selOpt{edFiles, edFilesName()})
}

// edOpen opens path with the editor id.
func edOpen(id, path string) error {
	if id != edFiles {
		for _, e := range edApps {
			if e.id != id {
				continue
			}
			if runtime.GOOS == "darwin" {
				return edRun("open", "-a", e.mac, path)
			}
			if p, err := exec.LookPath(e.cli); err == nil {
				return edRun(p, path)
			}
		}
	}
	switch runtime.GOOS {
	case "darwin":
		return edRun("open", path)
	case "windows":
		return edRun("explorer", path)
	}
	return edRun("xdg-open", path)
}

// ux17OpenEditor is ⌘O: the open chat's workspace in the chosen editor.
func (a *App) ux17OpenEditor() {
	key := a.current
	sel := a.cmpWsSelection(key)
	if sel.id == "" {
		a.showToast(i18n.T("chat.noWorkspaceToOpen", "This chat has no workspace to open"))
		return
	}
	ws := a.cmpWsFind(sel.id)
	if ws == nil { // not fetched yet: once the list is in
		a.cmpWsLoad(false, func() {
			if a.current == key && a.cmpWsFind(sel.id) != nil {
				a.ux17OpenEditor()
			}
		})
		return
	}
	if fi, err := os.Stat(ws.Path); ws.RemoteHostID != nil || err != nil || !fi.IsDir() {
		a.showToast(i18n.T("chat.workspaceNotHere", "This workspace isn't on this computer"))
		return
	}
	id, _ := a.edFavorite()
	if err := edOpen(id, ws.Path); err != nil {
		a.showError(err.Error())
	}
}
