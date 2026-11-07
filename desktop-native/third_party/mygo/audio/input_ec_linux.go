//go:build linux && (amd64 || arm64)

package audio

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// With VoiceProcessing, Linux records from an echo-cancel source: the
// app loads PulseAudio's module-echo-cancel (WebRTC's audio processing,
// else Speex's; PipeWire's pulse server maps it to its own echo-cancel
// module) on the default source and sink for as long as it records,
// records from its source, and plays through its sink (a route), so that
// the app's own sounds are what it cancels, as Chromium cancels what
// Chromium plays. When the default source already is an echo-cancel one,
// it is used as it is. Without a PulseAudio server, or when the module
// won't load, the input is a plain one.

var (
	paAsyncLoad sync.Once
	paAsyncErr  error

	paThreadedMainloopNew    func() uintptr
	paThreadedMainloopStart  func(m uintptr) int32
	paThreadedMainloopStop   func(m uintptr)
	paThreadedMainloopFree   func(m uintptr)
	paThreadedMainloopLock   func(m uintptr)
	paThreadedMainloopUnlock func(m uintptr)
	paThreadedMainloopGetAPI func(m uintptr) uintptr
	paContextNew             func(api uintptr, name *byte) uintptr
	paContextConnect         func(c uintptr, server *byte, flags int32, spawn uintptr) int32
	paContextGetState        func(c uintptr) int32
	paContextDisconnect      func(c uintptr)
	paContextUnref           func(c uintptr)
	paContextGetServerInfo   func(c uintptr, cb, user uintptr) uintptr
	paContextLoadModule      func(c uintptr, name, arg *byte, cb, user uintptr) uintptr
	paContextUnloadModule    func(c uintptr, idx uint32, cb, user uintptr) uintptr
	paContextGetModuleList   func(c uintptr, cb, user uintptr) uintptr
	paOperationGetState      func(op uintptr) int32
	paOperationUnref         func(op uintptr)

	// Callbacks, made once, answer into paReplies by their user value.
	paServerInfoCB, paIndexCB, paSuccessCB, paModuleCB uintptr
	paReplies                                          sync.Map // user -> *paReply
	paNextReply                                        atomic.Uintptr
)

const (
	paContextNoAutospawn = 1
	paContextReady       = 4
	paContextFailed      = 5
	paContextTerminated  = 6
	paOperationRunning   = 0
	paInvalidIndex       = ^uint32(0)
)

type paReply struct {
	index                    uint32
	serverName, sink, source string
	modules                  []paModule
}

type paModule struct {
	index     uint32
	name, arg string
}

// paModuleInfo is the start of pa_module_info.
type paModuleInfo struct {
	index          uint32
	name, argument *byte
}

// paServerInfo is the start of pa_server_info.
type paServerInfo struct {
	userName, hostName, serverVersion, serverName *byte
	sampleSpec                                    [12]byte
	defaultSinkName, defaultSourceName            *byte
}

func goString(p *byte) string {
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n))
}

func loadPulseAsync() error {
	paAsyncLoad.Do(func() {
		lib, err := purego.Dlopen("libpulse.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			paAsyncErr = err
			return
		}
		for name, fn := range map[string]any{
			"pa_threaded_mainloop_new":        &paThreadedMainloopNew,
			"pa_threaded_mainloop_start":      &paThreadedMainloopStart,
			"pa_threaded_mainloop_stop":       &paThreadedMainloopStop,
			"pa_threaded_mainloop_free":       &paThreadedMainloopFree,
			"pa_threaded_mainloop_lock":       &paThreadedMainloopLock,
			"pa_threaded_mainloop_unlock":     &paThreadedMainloopUnlock,
			"pa_threaded_mainloop_get_api":    &paThreadedMainloopGetAPI,
			"pa_context_new":                  &paContextNew,
			"pa_context_connect":              &paContextConnect,
			"pa_context_get_state":            &paContextGetState,
			"pa_context_disconnect":           &paContextDisconnect,
			"pa_context_unref":                &paContextUnref,
			"pa_context_get_server_info":      &paContextGetServerInfo,
			"pa_context_load_module":          &paContextLoadModule,
			"pa_context_unload_module":        &paContextUnloadModule,
			"pa_context_get_module_info_list": &paContextGetModuleList,
			"pa_operation_get_state":          &paOperationGetState,
			"pa_operation_unref":              &paOperationUnref,
		} {
			purego.RegisterLibFunc(fn, lib, name)
		}
		reply := func(user uintptr) *paReply {
			if v, ok := paReplies.Load(user); ok {
				return v.(*paReply)
			}
			return nil
		}
		paServerInfoCB = purego.NewCallback(func(c uintptr, info *paServerInfo, user uintptr) {
			if r := reply(user); r != nil && info != nil {
				r.serverName = goString(info.serverName)
				r.sink = goString(info.defaultSinkName)
				r.source = goString(info.defaultSourceName)
			}
		})
		paIndexCB = purego.NewCallback(func(c uintptr, idx uintptr, user uintptr) {
			if r := reply(user); r != nil {
				r.index = uint32(idx)
			}
		})
		paSuccessCB = purego.NewCallback(func(c uintptr, ok uintptr, user uintptr) {})
		paModuleCB = purego.NewCallback(func(c uintptr, info *paModuleInfo, eol int32, user uintptr) {
			if r := reply(user); r != nil && eol == 0 && info != nil {
				r.modules = append(r.modules, paModule{info.index, goString(info.name), goString(info.argument)})
			}
		})
	})
	return paAsyncErr
}

// A paControl is a connection to the PulseAudio server, for what the
// simple API can't do.
type paControl struct {
	m, c uintptr
}

func dialPulse() (*paControl, error) {
	if err := loadPulseAsync(); err != nil {
		return nil, err
	}
	p := &paControl{m: paThreadedMainloopNew()}
	if p.m == 0 {
		return nil, errors.New("audio: PulseAudio: no mainloop")
	}
	p.c = paContextNew(paThreadedMainloopGetAPI(p.m), cstr(appName()))
	if p.c == 0 {
		paThreadedMainloopFree(p.m)
		return nil, errors.New("audio: PulseAudio: no context")
	}
	if paContextConnect(p.c, nil, paContextNoAutospawn, 0) < 0 || paThreadedMainloopStart(p.m) < 0 {
		p.close()
		return nil, errors.New("audio: PulseAudio: can't connect")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		var st int32
		p.locked(func() { st = paContextGetState(p.c) })
		if st == paContextReady {
			return p, nil
		}
		if st == paContextFailed || st == paContextTerminated || time.Now().After(deadline) {
			p.close()
			return nil, errors.New("audio: PulseAudio: connection failed")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// call runs one operation, started by start under the mainloop's lock,
// and returns what its callback answered.
func (p *paControl) call(start func(user uintptr) uintptr) (*paReply, error) {
	r := &paReply{index: paInvalidIndex}
	user := paNextReply.Add(1)
	paReplies.Store(user, r)
	defer paReplies.Delete(user)
	var op uintptr
	p.locked(func() { op = start(user) })
	if op == 0 {
		return nil, errors.New("audio: PulseAudio: operation failed")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var st int32
		p.locked(func() { st = paOperationGetState(op) })
		if st != paOperationRunning {
			break
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	p.locked(func() { paOperationUnref(op) })
	return r, nil
}

// locked runs f holding the mainloop's lock. The lock is a pthread
// mutex, which only the thread that took it may release, so the
// goroutine stays on its thread until then: unlocking from another
// thread makes libpulse abort the process.
func (p *paControl) locked(f func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	paThreadedMainloopLock(p.m)
	defer paThreadedMainloopUnlock(p.m)
	f()
}

func (p *paControl) close() {
	if p.c != 0 {
		p.locked(func() {
			paContextDisconnect(p.c)
			paContextUnref(p.c)
		})
		p.c = 0
	}
	paThreadedMainloopStop(p.m)
	paThreadedMainloopFree(p.m)
}

// isEchoCancelSource reports whether a source's name is an echo-cancel
// one's, as module-echo-cancel and PipeWire's echo-cancel name theirs.
func isEchoCancelSource(name string) bool {
	n := strings.ToLower(strings.ReplaceAll(name, "_", "-"))
	return strings.Contains(n, "echo-cancel") || strings.Contains(n, "echocancel")
}

// openEchoCancel loads module-echo-cancel on the default devices, and
// returns its source and sink, and how to unload it. With an echo-cancel
// source already the default, it returns no sink and loads nothing.
func openEchoCancel() (source, sink string, proc Processing, unload func(), err error) {
	p, err := dialPulse()
	if err != nil {
		return "", "", Processing{}, nil, err
	}
	info, err := p.call(func(user uintptr) uintptr { return paContextGetServerInfo(p.c, paServerInfoCB, user) })
	if err != nil {
		p.close()
		return "", "", Processing{}, nil, err
	}
	if info.source == "" || info.sink == "" {
		p.close()
		return "", "", Processing{}, nil, ErrNoInput
	}
	pipewire := strings.Contains(strings.ToLower(info.serverName), "pipewire")
	if isEchoCancelSource(info.source) {
		p.close()
		return info.source, "", Processing{EchoCancellation: true, NoiseSuppression: true}, func() {}, nil
	}
	base := echoCancelBase()
	p.unloadStale(base)
	source = fmt.Sprintf("%s_echo_cancel_source_%d", base, os.Getpid())
	sink = fmt.Sprintf("%s_echo_cancel_sink_%d", base, os.Getpid())
	args := fmt.Sprintf("source_master=%s sink_master=%s source_name=%s sink_name=%s", info.source, info.sink, source, sink)
	// The cancellers in the order tried, with what each does besides.
	// WebRTC's (APM, as Chromium's) suppresses noise and, in PulseAudio,
	// controls gain digitally, leaving the hardware microphone volume
	// alone; PipeWire's has no gain control unless configured. Speex's
	// preprocessor denoises. Adrian's, the one left when neither was
	// built in (as in WSLg's PulseAudio), isn't used: measured, it took
	// 13.5 dB off the echo and 9.2 dB off the voice, too little to help.
	ns, all := Processing{EchoCancellation: true, NoiseSuppression: true}, Processing{true, true, true}
	type attempt struct {
		args string
		proc Processing
	}
	attempts := []attempt{
		{args + ` aec_method=webrtc aec_args="analog_gain_control=0 digital_gain_control=1"`, all},
		{args + " aec_method=webrtc", ns},
		{args + " aec_method=speex", ns},
	}
	if pipewire {
		// PipeWire's module has WebRTC's canceller only.
		attempts = attempts[1:2]
	}
	idx := paInvalidIndex
	for _, a := range attempts {
		r, err := p.call(func(user uintptr) uintptr {
			return paContextLoadModule(p.c, cstr("module-echo-cancel"), cstr(a.args), paIndexCB, user)
		})
		if err == nil && r.index != paInvalidIndex {
			idx, proc = r.index, a.proc
			break
		}
	}
	if idx == paInvalidIndex {
		p.close()
		return "", "", Processing{}, nil, errors.New("audio: PulseAudio: module-echo-cancel won't load")
	}
	unload = func() {
		p.call(func(user uintptr) uintptr { return paContextUnloadModule(p.c, idx, paSuccessCB, user) })
		p.close()
	}
	return source, sink, proc, unload, nil
}

// echoCancelBase is what the app's echo-cancel devices are named for.
func echoCancelBase() string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, appName())
}

// unloadStale unloads the echo-cancel modules an earlier run of the app
// loaded and didn't unload, because it crashed or was killed: the server
// keeps a module after the client that loaded it goes. Their source is
// named for the app and the process, and the process is gone.
func (p *paControl) unloadStale(base string) {
	r, err := p.call(func(user uintptr) uintptr { return paContextGetModuleList(p.c, paModuleCB, user) })
	if err != nil {
		return
	}
	for _, m := range r.modules {
		if pid, ok := staleEchoCancel(m, base); ok {
			if _, err := os.Stat(fmt.Sprintf("/proc/%d", pid)); errors.Is(err, os.ErrNotExist) {
				p.call(func(user uintptr) uintptr { return paContextUnloadModule(p.c, m.index, paSuccessCB, user) })
			}
		}
	}
}

// staleEchoCancel says whether m is an echo-cancel module of this app's,
// and the process that loaded it.
func staleEchoCancel(m paModule, base string) (int, bool) {
	if m.name != "module-echo-cancel" {
		return 0, false
	}
	prefix := "source_name=" + base + "_echo_cancel_source_"
	for _, f := range strings.Fields(m.arg) {
		if rest, ok := strings.CutPrefix(f, prefix); ok {
			pid, err := strconv.Atoi(rest)
			return pid, err == nil && pid > 0
		}
	}
	return 0, false
}
