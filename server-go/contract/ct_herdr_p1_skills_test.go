//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/herdr"
)

// TestCtHerdrSkillsBoot (herdr P1): the boot's alma-send-file and
// alma-swarm installs (registerHerdrRoutes). In node mode it records what
// Node writes into the seeded agents' folders against Go's texts; a fresh
// lazy go server writes the same with Node left down. Run alone:
//
//	CT_G23_BOOT=skills CT_RUN='^TestCtHerdrSkillsBoot$' sh server-go/scripts/contract.sh node
//	CT_G23_BOOT=skills ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtHerdrSkillsBoot$' sh server-go/scripts/contract.sh go
func TestCtHerdrSkillsBoot(t *testing.T) {
	if os.Getenv("CT_G23_BOOT") != "skills" {
		t.Skip("needs contract.sh's CT_G23_BOOT=skills seed")
	}
	// The servers' HOME is the sandbox, ALMA_CT_DATA's parent.
	home := filepath.Dir(os.Getenv("ALMA_CT_DATA"))
	if os.Getenv("ALMA_CT_DATA") == "" {
		t.Skip("no ALMA_CT_DATA")
	}
	c := newClient(t)
	c.get("/api/health").Want(200)
	want := map[string]string{}
	for _, d := range []string{".claude", ".agents", ".pi/agent", ".omp/agent"} {
		want[filepath.Join(home, d, "skills", herdr.SendSkillName, "SKILL.md")] = herdr.SendSkill
		want[filepath.Join(home, d, "skills", herdr.SwarmSkillName, "SKILL.md")] = herdr.SwarmSkill
	}
	// The user's own copy (no marker) stays as it is.
	want[filepath.Join(home, ".pi/agent/skills", herdr.SwarmSkillName, "SKILL.md")] = "my swarm\n"
	eventually(t, 20*time.Second, "the boot's skills", func() bool {
		for f, text := range want {
			b, err := os.ReadFile(f)
			if err != nil || string(b) != text {
				return false
			}
		}
		return true
	})
	if _, err := os.Stat(filepath.Join(home, ".codex")); err == nil {
		t.Fatal("~/.codex made for an agent that isn't installed")
	}
	if os.Getenv("ALMA_CT_SERVER") == "go" && os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_LAZY_FRESH") == "1" {
		logPath := os.Getenv("ALMA_CT_SERVER_LOG")
		g21NoNode(t, logPath, "herdr skills")
		b, _ := os.ReadFile(logPath)
		if n := strings.Count(string(b), "[GoLazy] herdr skill written: "); n != 7 {
			t.Fatalf("Go wrote %d skill files, want 7", n)
		}
	}
}
