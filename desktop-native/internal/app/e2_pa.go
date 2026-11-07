package app

import "github.com/egoist/mygo/ui"

// e2PaStillRegistered is main.ts's promptAppShortcuts map outliving a
// list toggle: PromptAppsManager's Switch only PUTs {enabled}, it never
// calls unregisterShortcut, so a shortcut registered this run (at startup
// or by the editor) keeps firing after the app is disabled and the list
// reloads. Only the editor (c2PaMarkSaved) or a restart drops it.
func e2PaStillRegistered(registered map[string]string, id, acc string) bool {
	return acc != "" && registered[id] == acc
}

// e2PaErrorDragStrip is the runner title bar's drag region (h-12,
// WebkitAppRegion: drag) kept over the load-error state: the window is
// frameless with hidden traffic lights, so without it the error window
// could not be moved. It is an empty absolute strip and does not shift
// the centred message.
func e2PaErrorDragStrip(c *ui.Context) {
	ui.Box(c.Key("e2-pa-drag")).Absolute().Left(0).Top(0).Right(0).Height(e2PaTitleH).DragWindow()
}

// e2PaTitleH is the runner's h-12 title bar (qw_pa_runner.go's title row).
const e2PaTitleH = 39
