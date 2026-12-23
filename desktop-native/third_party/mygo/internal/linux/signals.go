//go:build linux && (amd64 || arm64)

package linux

import (
	"os"
	"strconv"
	"sync"
	"syscall"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Signal handlers libraries install run on the stack of the thread they
// interrupt, unless they ask for the alternate one with SA_ONSTACK. A
// thread that runs Go code is on a goroutine stack, which is a small block
// of the Go heap: the kernel writes 1 to 3 KB of registers under the stack
// pointer there, and the handler its own frames, over whatever block comes
// before. Go gives its threads an alternate stack for this reason, and
// requires the flag of every handler (see os/signal, "Go programs that use
// cgo").
//
// WebKitGTK's JavaScriptCore, which the app's process gets with the first
// message or result of a page, installs two kinds without it:
//
//   - SIGSEGV and SIGBUS, chained to Go's. A nil dereference that Go would
//     turn into a panic then ends the app: "signal 11 received but handler
//     not on signal stack", "non-Go code set up signal handler without
//     SA_ONSTACK flag".
//   - SIGUSR1, with which its garbage collector stops the main thread while
//     it reads that thread's stack. The collector has a thread of its own
//     and stops the main one wherever it is, Go code included, again and
//     again until it is back in C. Each time some of the Go heap is lost:
//     "unknown caller pc", "unknown ABI part kind", "found pointer to free
//     object".
//
// guardSignals sets the flag on the first kind. The second cannot simply
// have it: the handler checks that it runs on the thread's own stack and
// has the collector try again if not, which would be forever. gcSignal
// (signals_*.s) takes its place, on the alternate stack, and goes back to
// the thread's stack for the handler if that is where the thread was
// stopped. In Go code the handler runs on the alternate stack, finds that
// it cannot stop the thread there, and the collector tries again, as it did
// before, now without the damage.

const (
	saOnStack  = 0x08000000
	sigDefault = 0
	sigIgnore  = 1
	numSignals = 64
)

// kernelSigaction is the kernel's struct sigaction, the same on amd64 and
// arm64.
type kernelSigaction struct {
	handler  uintptr
	flags    uint64
	restorer uintptr
	mask     uint64
}

func sigaction(sig int, set, old *kernelSigaction) error {
	_, _, e := syscall.RawSyscall6(syscall.SYS_RT_SIGACTION, uintptr(sig),
		uintptr(unsafe.Pointer(set)), uintptr(unsafe.Pointer(old)), unsafe.Sizeof(set.mask), 0, 0)
	if e != 0 {
		return e
	}
	return nil
}

// Read by gcSignal.
var (
	// The stack of the main thread, the one JavaScriptCore stops.
	mainStackLo, mainStackHi uintptr
	// JavaScriptCore's handler.
	gcHandler uintptr
)

// gcSignalThunk returns the address of gcSignal, a C signal handler.
func gcSignalThunk() uintptr

// gcSignalNumber is the signal JavaScriptCore stops threads with.
func gcSignalNumber() int {
	if n, err := strconv.Atoi(os.Getenv("JSC_SIGNAL_FOR_GC")); err == nil && n > 0 && n <= numSignals {
		return n
	}
	return int(syscall.SIGUSR1)
}

// guardSignals makes the signal handlers libraries have installed run on
// the alternate stack. Call it on the main thread, after anything that may
// have installed one; it costs a few microseconds.
func guardSignals() {
	gc := gcSignalNumber()
	for sig := 1; sig <= numSignals; sig++ {
		var sa kernelSigaction
		if sigaction(sig, nil, &sa) != nil || sa.handler == sigDefault || sa.handler == sigIgnore || sa.flags&saOnStack != 0 {
			continue
		}
		if sig == gc {
			if !findMainStack() {
				continue
			}
			gcHandler = sa.handler
			sa.handler = gcSignalThunk()
			// Nothing else may come while gcSignal is between stacks.
			sa.mask = ^uint64(0)
		}
		sa.flags |= saOnStack
		_ = sigaction(sig, &sa, nil)
	}
}

var guardJSOnce sync.Once

// guardJSSignals is guardSignals for the first value a page hands the app:
// JavaScriptCore installs some of its handlers only when it makes its
// first VM, and that is when this process gets one.
func guardJSSignals() { guardJSOnce.Do(guardSignals) }

// findMainStack finds the main thread's stack the way JavaScriptCore does,
// which compares with it.
func findMainStack() bool {
	if mainStackHi != 0 {
		return true
	}
	var self func() uintptr
	var getAttr func(thread uintptr, attr unsafe.Pointer) int32
	var getStack func(attr unsafe.Pointer, addr, size *uintptr) int32
	var destroy func(attr unsafe.Pointer) int32
	if !bind(purego.RTLD_DEFAULT, &self, "pthread_self") ||
		!bind(purego.RTLD_DEFAULT, &getAttr, "pthread_getattr_np") ||
		!bind(purego.RTLD_DEFAULT, &getStack, "pthread_attr_getstack") ||
		!bind(purego.RTLD_DEFAULT, &destroy, "pthread_attr_destroy") {
		return false
	}
	var attr [16]uint64 // pthread_attr_t: 56 bytes on amd64, 64 on arm64
	if getAttr(self(), unsafe.Pointer(&attr)) != 0 {
		return false
	}
	defer destroy(unsafe.Pointer(&attr))
	var addr, size uintptr
	if getStack(unsafe.Pointer(&attr), &addr, &size) != 0 || addr == 0 || size == 0 {
		return false
	}
	mainStackLo, mainStackHi = addr, addr+size
	return true
}
