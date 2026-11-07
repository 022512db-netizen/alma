//go:build linux && (amd64 || arm64)

package audio

import (
	"fmt"
	"os"
	"sort"
	"sync/atomic"
	"testing"
	"time"
)

func TestStaleEchoCancel(t *testing.T) {
	for _, c := range []struct {
		m   paModule
		pid int
		ok  bool
	}{
		{paModule{1, "module-echo-cancel", "source_master=a sink_master=b source_name=Alma_echo_cancel_source_42 sink_name=Alma_echo_cancel_sink_42 aec_method=webrtc"}, 42, true},
		{paModule{2, "module-echo-cancel", "source_name=Other_echo_cancel_source_42"}, 0, false},
		{paModule{3, "module-echo-cancel", "source_name=Alma_echo_cancel_source_x"}, 0, false},
		{paModule{4, "module-loopback", "source_name=Alma_echo_cancel_source_42"}, 0, false},
		{paModule{5, "module-echo-cancel", "source_name=mine"}, 0, false},
	} {
		pid, ok := staleEchoCancel(c.m, "Alma")
		if pid != c.pid || ok != c.ok {
			t.Errorf("module %d: got %d %v, want %d %v", c.m.index, pid, ok, c.pid, c.ok)
		}
	}
}

// echoCancelModules lists the server's echo-cancel modules' arguments.
func echoCancelModules(t *testing.T) []string {
	p, err := dialPulse()
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	r, err := p.call(func(user uintptr) uintptr { return paContextGetModuleList(p.c, paModuleCB, user) })
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range r.modules {
		if m.name == "module-echo-cancel" {
			out = append(out, m.arg)
		}
	}
	return out
}

// TestEchoCancelLeftovers leaves a module as a crashed run would, one
// for a process that is gone, and checks that opening an input unloads
// it. It runs only with MYGO_AEC_PROBE set, against a test server.
func TestEchoCancelLeftovers(t *testing.T) {
	if os.Getenv("MYGO_AEC_PROBE") == "" {
		t.Skip("set MYGO_AEC_PROBE")
	}
	p, err := dialPulse()
	if err != nil {
		t.Skip(err)
	}
	info, _ := p.call(func(user uintptr) uintptr { return paContextGetServerInfo(p.c, paServerInfoCB, user) })
	base := echoCancelBase()
	const dead = 4194304 // pid_max can be at most this, so no process has it
	args := fmt.Sprintf("source_master=%s sink_master=%s source_name=%s_echo_cancel_source_%d sink_name=%s_echo_cancel_sink_%d aec_method=webrtc",
		info.source, info.sink, base, dead, base, dead)
	r, err := p.call(func(user uintptr) uintptr {
		return paContextLoadModule(p.c, cstr("module-echo-cancel"), cstr(args), paIndexCB, user)
	})
	p.close()
	if err != nil || r.index == paInvalidIndex {
		t.Skipf("module-echo-cancel won't load: %v", err)
	}
	t.Logf("before: %q", echoCancelModules(t))
	in, err := OpenInput(InputOptions{VoiceProcessing: true}, func([]float32) {})
	if err != nil {
		t.Fatal(err)
	}
	during := echoCancelModules(t)
	in.Close()
	after := echoCancelModules(t)
	t.Logf("while recording: %q", during)
	t.Logf("after: %q", after)
	for _, a := range append(during, after...) {
		if pid, _ := staleEchoCancel(paModule{name: "module-echo-cancel", arg: a}, base); pid == dead {
			t.Fatalf("the leftover module is still loaded: %s", a)
		}
	}
}

// TestVoiceStartLatency measures how long an input takes from open to
// its first samples, with voice processing and without. It runs only
// with MYGO_AEC_PROBE set.
func TestVoiceStartLatency(t *testing.T) {
	if os.Getenv("MYGO_AEC_PROBE") == "" {
		t.Skip("set MYGO_AEC_PROBE")
	}
	first := func(voice bool) (open, frames time.Duration) {
		var got atomic.Bool
		ch := make(chan struct{})
		start := time.Now()
		in, err := OpenInput(InputOptions{VoiceProcessing: voice}, func([]float32) {
			if got.CompareAndSwap(false, true) {
				close(ch)
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		open = time.Since(start)
		select {
		case <-ch:
		case <-time.After(3 * time.Second):
			t.Skip("no samples in 3 s: the input is silent until something is connected")
		}
		frames = time.Since(start)
		in.Close()
		time.Sleep(300 * time.Millisecond)
		return open, frames
	}
	median := func(d []time.Duration) time.Duration {
		sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
		return d[len(d)/2]
	}
	first(false)
	for _, voice := range []bool{false, true} {
		var opens, frames []time.Duration
		for range 7 {
			o, f := first(voice)
			opens, frames = append(opens, o), append(frames, f)
		}
		t.Logf("voice processing %v: open %v, first samples %v (medians of 7; %v)", voice, median(opens), median(frames), frames)
	}
}
