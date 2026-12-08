//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TestCtG23Boot: lazy boot's audit (G23), one seeded condition per launch.
// secrets wakes Node at boot with its reason; hooks (an app.ready rule)
// is Go's since G52 (TestCtG52AppReady), which leaves Node down; resume (an
// interrupted tool call, no model to resume it with) is Go's recovery
// pass's since G51, which finds no model and leaves Node down; image
// wakes it 30 s after boot (the legacy base64 image sweep); herdr (on the
// machine, not running) is watched by Go and email starts its runners in
// Go, both with Node left down. core (an installed Herdr Core, started by
// Go) is TestCtHerdrCoreStart's. Run alone:
//
//	CT_G23_BOOT=<class> ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtG23Boot$' sh server-go/scripts/contract.sh go
func TestCtG23Boot(t *testing.T) {
	class := os.Getenv("CT_G23_BOOT")
	if class == "" {
		t.Skip("needs contract.sh's CT_G23_BOOT=<class> seed")
	}
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	if os.Getenv("ALMA_CT_SERVER") != "go" || os.Getenv("ALMA_GO_LAZY_NODE") != "1" || os.Getenv("ALMA_CT_LAZY_FRESH") != "1" || logPath == "" {
		t.Skip("a fresh lazy go server only")
	}
	c := newClient(t)
	c.get("/api/health").Want(200)
	serverLog := func() string {
		b, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	firstWake := func() string {
		l := serverLog()
		i := strings.Index(l, "[GoLazy] wake ")
		if i < 0 {
			return ""
		}
		l = l[i+len("[GoLazy] wake "):]
		if j := strings.IndexByte(l, '\n'); j >= 0 {
			l = l[:j]
		}
		return strings.TrimSpace(l)
	}
	bootWake := map[string]string{
		"secrets": "boot: secrets to seal",
	}
	switch class {
	case "core":
		t.Skip("TestCtHerdrCoreStart")
	case "resume":
		eventually(t, 20*time.Second, "lazy boot", func() bool { return strings.Contains(serverLog(), "[GoLazy] Node not started") })
		eventually(t, 30*time.Second, "Go's recovery pass", func() bool {
			return strings.Contains(serverLog(), `[StartupRecovery] Not resuming thread ct-g23b-resume ("ct g23b"): no-model`)
		})
		if w := firstWake(); w != "" {
			t.Fatalf("woken: %q", w)
		}
		g21NoNode(t, logPath, "recovery")
	case "hooks":
		eventually(t, 20*time.Second, "lazy boot", func() bool { return strings.Contains(serverLog(), "[GoLazy] Node not started") })
		time.Sleep(3 * time.Second)
		if w := firstWake(); w != "" {
			t.Fatalf("woken: %q", w)
		}
		g21NoNode(t, logPath, "hooks.json app.ready")
	case "secrets":
		var got string
		eventually(t, 20*time.Second, "a boot wake", func() bool { got = firstWake(); return got != "" })
		if got != bootWake[class] {
			t.Fatalf("first wake %q, want %q", got, bootWake[class])
		}
		if strings.Contains(serverLog(), "[GoLazy] Node not started") {
			t.Fatal("a boot wake and Node not started both")
		}
	case "herdr":
		// herdr P1b: Go polls herdr (every 10 s with no socket, 2 s with a
		// dead one) and leaves Node down while nothing answers.
		eventually(t, 20*time.Second, "lazy boot", func() bool { return strings.Contains(serverLog(), "[GoLazy] Node not started") })
		time.Sleep(12 * time.Second)
		if w := firstWake(); w != "" {
			t.Fatalf("woken with herdr offline: %q", w)
		}
		g21NoNode(t, logPath, "herdr offline")
	case "image":
		eventually(t, 20*time.Second, "lazy boot", func() bool { return strings.Contains(serverLog(), "[GoLazy] Node not started") })
		if w := firstWake(); w != "" {
			t.Fatalf("woken at boot: %q", w)
		}
		var got string
		eventually(t, 75*time.Second, "the image sweep's wake", func() bool { got = firstWake(); return got != "" })
		if got != "legacy image sweep" {
			t.Fatalf("first wake %q, want the image sweep", got)
		}
	case "email":
		eventually(t, 20*time.Second, "lazy boot", func() bool { return strings.Contains(serverLog(), "[GoLazy] Node not started") })
		eventually(t, 30*time.Second, "the runner's status", func() bool {
			for _, v := range c.get("/api/email/accounts").Want(200).Arr() {
				if dig(v, "id") == "ct-g23b-mail" {
					s := str(dig(v, "status"))
					return s != "" && s != "unknown"
				}
			}
			return false
		})
		g21NoNode(t, logPath, "email runners")
	default:
		t.Fatalf("unknown class %q", class)
	}
}
