//go:build darwin

package fswatch

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

// An FSEvents stream over the tree tells the kqueue tree which files
// without a descriptor changed, so they are stat'ed when they change
// instead of every darwinPoll. Stat'ing them all on a timer cost a TCC
// check per file each time on an external drive: a workspace of a few
// hundred files there kept tccd busy (Discord: Ray). FSEvents is reached
// through purego, as the native desktop does, since the server has no cgo.

// FSEventStreamCreateFlags and FSEventStreamEventFlags.
const (
	fseNoDefer         = 0x00000002
	fseFileEvents      = 0x00000010
	fseMustScanSubDirs = 0x00000001
	fseUserDropped     = 0x00000002
	fseKernelDropped   = 0x00000004
	fseEventIdsWrapped = 0x00000008
	fseHistoryDone     = 0x00000010
)

const (
	// fseLatency lets FSEvents gather a burst; well under darwinBatch's
	// worth of delay that the tree adds anyway.
	fseLatency = 0.03
	// fsePendCap is how many paths a stream holds before the tree looks at
	// every file instead.
	fsePendCap = 4096
	fseUTF8    = 0x08000100 // kCFStringEncodingUTF8
)

var (
	fseStreamCreate     func(alloc, callback uintptr, context *fseContext, paths uintptr, sinceWhen uint64, latency float64, flags uint32) uintptr
	fseStreamStart      func(stream uintptr) uint8
	fseStreamStop       func(stream uintptr)
	fseStreamInvalidate func(stream uintptr)
	fseStreamRelease    func(stream uintptr)
	fseStreamSetQueue   func(stream, queue uintptr)

	cfStringCreate        func(alloc uintptr, s *byte, encoding uint32) uintptr
	cfArrayCreate         func(alloc uintptr, values *uintptr, n int, callbacks uintptr) uintptr
	cfRelease             func(ref uintptr)
	kCFTypeArrayCallBacks uintptr

	dispatchQueueCreate func(label *byte, attr uintptr) uintptr
	dispatchSyncF       func(queue, context, work uintptr)
	libcRealpath        func(path, resolved *byte) uintptr

	// One callback, one flush and one serial queue for the process,
	// made with the first stream and never freed.
	fseCallback, fseFlush, fseQueue uintptr
	fseOnce                         sync.Once
	fseErr                          error
)

func loadFSEvents() error {
	fseOnce.Do(func() {
		defer func() {
			if r := recover(); r != nil {
				fseErr = fmt.Errorf("fsevents: %v", r)
			}
		}()
		cs, err := purego.Dlopen("/System/Library/Frameworks/CoreServices.framework/CoreServices", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			fseErr = err
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			fseErr = err
			return
		}
		purego.RegisterLibFunc(&fseStreamCreate, cs, "FSEventStreamCreate")
		purego.RegisterLibFunc(&fseStreamStart, cs, "FSEventStreamStart")
		purego.RegisterLibFunc(&fseStreamStop, cs, "FSEventStreamStop")
		purego.RegisterLibFunc(&fseStreamInvalidate, cs, "FSEventStreamInvalidate")
		purego.RegisterLibFunc(&fseStreamRelease, cs, "FSEventStreamRelease")
		purego.RegisterLibFunc(&fseStreamSetQueue, cs, "FSEventStreamSetDispatchQueue")
		purego.RegisterLibFunc(&cfStringCreate, cf, "CFStringCreateWithCString")
		purego.RegisterLibFunc(&cfArrayCreate, cf, "CFArrayCreate")
		purego.RegisterLibFunc(&cfRelease, cf, "CFRelease")
		if kCFTypeArrayCallBacks, err = purego.Dlsym(cf, "kCFTypeArrayCallBacks"); err != nil {
			fseErr = err
			return
		}
		purego.RegisterLibFunc(&dispatchQueueCreate, purego.RTLD_DEFAULT, "dispatch_queue_create")
		purego.RegisterLibFunc(&dispatchSyncF, purego.RTLD_DEFAULT, "dispatch_sync_f")
		realpath := "realpath$DARWIN_EXTSN" // the UNIX03 one on Intel
		if _, err := purego.Dlsym(purego.RTLD_DEFAULT, realpath); err != nil {
			realpath = "realpath"
		}
		purego.RegisterLibFunc(&libcRealpath, purego.RTLD_DEFAULT, realpath)
		fseCallback = purego.NewCallback(fseEvents)
		fseFlush = purego.NewCallback(func() {})
		label := []byte("alma.fswatch\x00")
		fseQueue = dispatchQueueCreate(&label[0], 0)
		runtime.KeepAlive(label)
		if fseQueue == 0 {
			fseErr = errors.New("fsevents: no dispatch queue")
		}
	})
	return fseErr
}

// fseContext mirrors FSEventStreamContext; info names the stream.
type fseContext struct {
	version, info, retain, release, copyDescription uintptr
}

// fseStream collects the paths FSEvents names under root, relative to it,
// and pokes wakeW so the tree's kqueue loop takes them.
type fseStream struct {
	root    string // as FSEvents names it
	wakeW   int
	stream  uintptr
	started bool
	ctx     fseContext
	// touch, when set, is told of each path instead (Quiet); all when
	// changes were dropped or the path isn't under root.
	touch func(rel string, all bool)

	mu  sync.Mutex
	rel []string
	all bool // changes were dropped: look at every file
}

var fseStreams = struct {
	sync.Mutex
	m    map[uintptr]*fseStream
	next uintptr
}{m: map[uintptr]*fseStream{}}

func fseEvents(stream, info, n, paths, flags, ids uintptr) uintptr {
	fseStreams.Lock()
	s := fseStreams.m[info]
	fseStreams.Unlock()
	if s == nil {
		return 0
	}
	ps, fs := ptrOf(paths), ptrOf(flags)
	if s.touch != nil {
		for i := uintptr(0); i < n; i++ {
			f := *(*uint32)(unsafe.Add(fs, i*4))
			if f&fseHistoryDone != 0 {
				continue
			}
			p := *(*uintptr)(unsafe.Add(ps, i*unsafe.Sizeof(uintptr(0))))
			if p == 0 || f&(fseMustScanSubDirs|fseUserDropped|fseKernelDropped|fseEventIdsWrapped) != 0 {
				s.touch("", true)
				continue
			}
			rel, ok := strings.CutPrefix(cString(ptrOf(p)), s.root+"/")
			s.touch(strings.TrimSuffix(rel, "/"), !ok)
		}
		return 0
	}
	s.mu.Lock()
	for i := uintptr(0); i < n; i++ {
		f := *(*uint32)(unsafe.Add(fs, i*4))
		if f&(fseMustScanSubDirs|fseUserDropped|fseKernelDropped|fseEventIdsWrapped) != 0 {
			s.all = true
			continue
		}
		if f&fseHistoryDone != 0 {
			continue
		}
		p := *(*uintptr)(unsafe.Add(ps, i*unsafe.Sizeof(uintptr(0))))
		if p == 0 {
			continue
		}
		if rel, ok := strings.CutPrefix(cString(ptrOf(p)), s.root+"/"); ok && rel != "" {
			if len(s.rel) >= fsePendCap {
				s.all = true
			} else {
				s.rel = append(s.rel, rel)
			}
		}
	}
	s.mu.Unlock()
	_, _ = unix.Write(s.wakeW, []byte{0}) // full pipe: a wake is pending already
	return 0
}

// take hands over what came in.
func (s *fseStream) take() ([]string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rel, all := s.rel, s.all
	s.rel, s.all = nil, false
	return rel, all
}

func ptrOf(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

func cString(p unsafe.Pointer) string {
	n := 0
	for *(*byte)(unsafe.Add(p, n)) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(p), n))
}

// canonicalPath is path as it is on disk (FSEvents' names), or path.
func canonicalPath(path string) string {
	in := append([]byte(path), 0)
	var out [1024]byte // PATH_MAX
	if libcRealpath(&in[0], &out[0]) == 0 {
		return path
	}
	for i, c := range out {
		if c == 0 {
			return strings.TrimSuffix(string(out[:i]), "/")
		}
	}
	return path
}

// startFSEvents streams the changes under root from now on.
func startFSEvents(root string, wakeW int) (*fseStream, error) {
	return startStream(&fseStream{wakeW: wakeW}, root, fseLatency, fseNoDefer|fseFileEvents)
}

// openFSEvents streams the changes under root to touch.
func openFSEvents(root string, latency float64, flags uint32, touch func(rel string, all bool)) (*fseStream, error) {
	return startStream(&fseStream{touch: touch}, root, latency, flags)
}

func startStream(s *fseStream, root string, latency float64, flags uint32) (*fseStream, error) {
	if err := loadFSEvents(); err != nil {
		return nil, err
	}
	s.root = canonicalPath(root)
	path := append([]byte(s.root), 0)
	cfPath := cfStringCreate(0, &path[0], fseUTF8)
	runtime.KeepAlive(path)
	if cfPath == 0 {
		return nil, errors.New("fsevents: no CFString")
	}
	values := []uintptr{cfPath}
	cfPaths := cfArrayCreate(0, &values[0], 1, kCFTypeArrayCallBacks)
	runtime.KeepAlive(values)
	if cfPaths == 0 {
		cfRelease(cfPath)
		return nil, errors.New("fsevents: no CFArray")
	}
	fseStreams.Lock()
	fseStreams.next++
	s.ctx.info = fseStreams.next
	fseStreams.m[s.ctx.info] = s
	fseStreams.Unlock()
	// kFSEventStreamEventIdSinceNow: the tree has just been scanned.
	s.stream = fseStreamCreate(0, fseCallback, &s.ctx, cfPaths, ^uint64(0), latency, flags)
	cfRelease(cfPaths)
	cfRelease(cfPath)
	if s.stream == 0 {
		s.stop()
		return nil, errors.New("fsevents: no stream")
	}
	fseStreamSetQueue(s.stream, fseQueue)
	if fseStreamStart(s.stream) == 0 {
		s.stop()
		return nil, errors.New("fsevents: stream did not start")
	}
	s.started = true
	return s, nil
}

// stop ends the stream; once it returns no callback touches s.
func (s *fseStream) stop() {
	if s.stream != 0 {
		if s.started {
			fseStreamStop(s.stream)
		}
		fseStreamInvalidate(s.stream)
		dispatchSyncF(fseQueue, 0, fseFlush)
		fseStreamRelease(s.stream)
		s.stream = 0
	}
	fseStreams.Lock()
	delete(fseStreams.m, s.ctx.info)
	fseStreams.Unlock()
}
