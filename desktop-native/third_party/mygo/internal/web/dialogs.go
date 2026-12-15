//go:build js

package web

import (
	"syscall/js"

	"github.com/egoist/mygo/internal/platform"
)

// dialogs implements file open, file save, and message dialogs in browsers.
type dialogs struct{ b *Backend }

// ShowOpenDialog opens the browser's file picker via a hidden <input type="file">
// and stores chosen files in the /mygo-drop virtual FS so os.Stat / os.ReadFile /
// os.Open work identically to drag-and-drop and desktop dialogs.
// Directory-only pickers remain unsupported because browsers cannot expose real
// local filesystem paths.
func (d dialogs) ShowOpenDialog(_ platform.Window, o *platform.OpenDialogOptions, cb func([]string, error)) {
	if o != nil && o.OpenDirectories && !o.OpenFiles {
		cb(nil, errUnsupported)
		return
	}
	d.b.openFileDialog(o, cb)
}

// ShowSaveDialog allocates a write-once virtual path under /mygo-save/<n>/<name>;
// writing and closing that file via os.WriteFile / os.Create triggers a browser
// download of its bytes.
func (dialogs) ShowSaveDialog(_ platform.Window, o *platform.SaveDialogOptions, cb func(string, error)) {
	var def string
	var filters []platform.FileFilter
	if o != nil {
		def, filters = o.DefaultPath, o.Filters
	}
	cb(drops.prepareSave(saveDialogName(def, filters)), nil)
}

// ShowMessageBox asks with the browser's own dialogs: an alert for one
// button, a confirm for more, whose OK is the first button and Cancel the
// cancel button.
func (dialogs) ShowMessageBox(_ platform.Window, o *platform.MessageBoxOptions, cb func(platform.MessageBoxResult, error)) {
	text := o.Message
	if o.Detail != "" {
		text += "\n\n" + o.Detail
	}
	if len(o.Buttons) <= 1 {
		js.Global().Call("alert", text)
		cb(platform.MessageBoxResult{}, nil)
		return
	}
	res := o.CancelID
	if js.Global().Call("confirm", text).Bool() {
		res = 0
		if res == o.CancelID {
			res = 1
		}
	}
	cb(platform.MessageBoxResult{Response: res, CheckboxChecked: o.CheckboxChecked}, nil)
}

func (b *Backend) openFileDialog(o *platform.OpenDialogOptions, cb func([]string, error)) {
	if b.cancelOpen != nil {
		b.cancelOpen()
	}
	doc := js.Global().Get("document")
	body := doc.Get("body")
	if body.IsNull() || body.IsUndefined() {
		cb(nil, errUnsupported)
		return
	}
	input := doc.Call("createElement", "input")
	input.Set("type", "file")
	input.Set("tabIndex", -1)
	input.Call("setAttribute", "aria-hidden", "true")
	st := input.Get("style")
	st.Set("position", "fixed")
	st.Set("left", "-9999px")
	st.Set("top", "0")
	st.Set("opacity", "0")
	st.Set("pointerEvents", "none")
	if o != nil {
		if o.Multiple {
			input.Set("multiple", true)
		}
		if accept := fileDialogAccept(o.Filters); accept != "" {
			input.Set("accept", accept)
		}
	}
	body.Call("appendChild", input)

	b.openSeq++
	seq := b.openSeq
	settled := false
	var onChange, onCancel js.Func
	var cancelFn func()
	cleanup := func() {
		input.Call("removeEventListener", "change", onChange)
		input.Call("removeEventListener", "cancel", onCancel)
		input.Call("remove")
		if b.openSeq == seq {
			b.cancelOpen = nil
		}
		onChange.Release()
		onCancel.Release()
	}
	finish := func(paths []string, err error) {
		if settled {
			return
		}
		settled = true
		cleanup()
		cb(paths, err)
	}
	cancelFn = func() {
		finish(nil, nil)
	}
	onCancel = js.FuncOf(func(js.Value, []js.Value) any {
		b.sync(func() { finish(nil, nil) })
		return nil
	})
	onChange = js.FuncOf(func(js.Value, []js.Value) any {
		b.sync(func() {
			if settled {
				return
			}
			list := input.Get("files")
			n := 0
			if !list.IsNull() && !list.IsUndefined() {
				n = list.Length()
			}
			if n == 0 {
				finish(nil, nil)
				return
			}
			settled = true
			names := make([]string, n)
			reads := make([]any, n)
			for i := range names {
				f := list.Index(i)
				names[i] = f.Get("name").String()
				reads[i] = f.Call("arrayBuffer")
			}
			cleanup()
			var done js.Func
			done = js.FuncOf(func(_ js.Value, args []js.Value) any {
				done.Release()
				results := args[0]
				b.sync(func() {
					var kept []string
					var data [][]byte
					for i, name := range names {
						r := results.Index(i)
						if r.Get("status").String() != "fulfilled" {
							continue
						}
						buf := js.Global().Get("Uint8Array").New(r.Get("value"))
						raw := make([]byte, buf.Length())
						js.CopyBytesToGo(raw, buf)
						kept, data = append(kept, name), append(data, raw)
					}
					if len(kept) == 0 {
						cb(nil, nil)
						return
					}
					cb(drops.add(kept, data), nil)
				})
				return nil
			})
			js.Global().Get("Promise").Call("allSettled", reads).Call("then", done)
		})
		return nil
	})
	b.cancelOpen = cancelFn
	input.Call("addEventListener", "change", onChange)
	input.Call("addEventListener", "cancel", onCancel)
	input.Call("click")
}
