//go:build darwin

package darwin

import (
	"maps"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/transfer"
)

// Files dragged as promises: the screenshot thumbnail of screencaptureui,
// a Mail attachment, a photo from Photos, an entry of an archive. Their
// pasteboard items name no file (public.file-url), only the promise of
// one; NSFilePromiseReceiver has their source write them into a folder of
// the destination's choosing. As Windows' virtual files
// (windows/surface_drop_virtual.go), the surface has them written to a
// new temporary folder and drops their paths.

// promiseTypes are the pasteboard types of a file promise.
var promiseTypes = sync.OnceValue(func() map[string]bool {
	m := map[string]bool{}
	if !hasClass("NSFilePromiseReceiver") {
		return m
	}
	withPool(func() {
		for _, t := range arrayItems(send(class("NSFilePromiseReceiver"), "readableDraggedTypes")) {
			m[goString(t)] = true
		}
	})
	return m
})

// promiseTypeIDs are promiseTypes as NSStrings, to register for drags.
func promiseTypeIDs() []id {
	var ids []id
	for t := range promiseTypes() {
		ids = append(ids, nsString(t))
	}
	return ids
}

// promiseItem reports whether a pasteboard item holds a file promise and
// no file URL.
func promiseItem(item id) (promise bool) {
	for _, t := range arrayItems(send(item, "types")) {
		name := goString(t)
		if name == "public.file-url" {
			return false
		}
		if promiseTypes()[name] {
			promise = true
		}
	}
	return promise
}

// promiseReceived, set by tests, is told the receivers of a drop.
var promiseReceived func(receivers []id, dir string)

// promiseTimeout bounds the wait for a source that never writes its files.
const promiseTimeout = 60 * time.Second

// receivePromises has the file promises of pb written into a new
// temporary folder and calls done, through post, with the file URLs each
// promise item wrote, by the index of its receiver among the pasteboard's
// promise items. A promise that failed writes none.
func receivePromises(pb id, post func(func()), done func(files map[int][]string)) bool {
	if !hasClass("NSFilePromiseReceiver") {
		return false
	}
	dir, err := os.MkdirTemp("", "mygo-drop-")
	if err != nil {
		return false
	}
	var receivers []id
	withPool(func() {
		for _, r := range arrayItems(send(pb, "readObjectsForClasses:options:", uintptr(nsArray(class("NSFilePromiseReceiver"))), 0)) {
			receivers = append(receivers, retain(r))
		}
	})
	if len(receivers) == 0 {
		os.Remove(dir)
		return false
	}
	if promiseReceived != nil {
		promiseReceived(receivers, dir)
	}
	queue := send(send(class("NSOperationQueue"), "alloc"), "init")
	var mu sync.Mutex
	files := map[int][]string{}
	left := 0
	finished := false
	finish := func() {
		// Called with mu held, once.
		finished = true
		got := files
		post(func() {
			for _, r := range receivers {
				release(r)
			}
			release(queue)
			done(got)
		})
	}
	expect := make([]int, len(receivers))
	withPool(func() {
		for i, r := range receivers {
			expect[i] = max(1, len(arrayItems(send(r, "fileNames"))))
			left += expect[i]
		}
	})
	withPool(func() {
		dest := fileURL(dir)
		for i, r := range receivers {
			n := 0
			reader := newBlock(func(_ objc.Block, u, nserr id) {
				var p string
				if nserr == 0 && u != 0 {
					p = goString(send(u, "absoluteString"))
				}
				mu.Lock()
				defer mu.Unlock()
				if finished || n >= expect[i] {
					return
				}
				n++
				if p != "" {
					files[i] = append(files[i], p)
				}
				if left--; left == 0 {
					finish()
				}
			})
			send(r, "receivePromisedFilesAtDestination:options:operationQueue:reader:", uintptr(dest), uintptr(send(class("NSDictionary"), "dictionary")), uintptr(queue), uintptr(reader))
			reader.Release()
		}
	})
	time.AfterFunc(promiseTimeout, func() {
		mu.Lock()
		defer mu.Unlock()
		if !finished {
			finish()
		}
	})
	return true
}

// dropPromises drops, once their sources wrote them, the promised files of
// a drop whose items name none, with the data of the other formats the
// content took (reps, by item). It reports false when the drop has no
// such item.
func (s *surface) dropPromises(pb id, items []id, reps [][]transfer.Representation, x, y float64, d *platform.DataDragEvent) bool {
	var promised []int // the item of each receiver
	write := map[int]bool{}
	for i, item := range items {
		for _, t := range arrayItems(send(item, "types")) {
			if promiseTypes()[goString(t)] {
				promised = append(promised, i)
				write[i] = promiseItem(item)
				break
			}
		}
	}
	if !slices.Contains(slices.Collect(maps.Values(write)), true) {
		return false
	}
	uris := slices.Contains(d.Formats, transfer.URIList)
	return receivePromises(pb, s.w.b.runOnMain, func(files map[int][]string) {
		if s.w.closed {
			return
		}
		var out []transfer.Item
		for i := range items {
			r := slices.Clone(reps[i])
			var more []transfer.Item
			for k, at := range promised {
				if at != i || !write[i] {
					continue
				}
				for n, u := range files[k] {
					fr := []transfer.Representation{transfer.Bytes(transfer.FileList, []byte(u))}
					if uris {
						fr = append(fr, transfer.Bytes(transfer.URIList, []byte(u)))
					}
					if n == 0 {
						r = append(r, fr...)
					} else {
						more = append(more, transfer.NewItem(fr...))
					}
				}
			}
			if len(r) > 0 {
				out = append(out, transfer.NewItem(r...))
			}
			out = append(out, more...)
		}
		d.Data = transfer.New(out...)
		s.send(platform.SurfaceEvent{Kind: platform.DataDrop, X: x, Y: y, Drag: d})
	})
}
