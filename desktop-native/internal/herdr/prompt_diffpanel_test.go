package herdr

import "testing"

// Claude Code's /diff panel draws its edge down rows left blank, so on a
// mostly empty screen few rows have text left of it; it is still cut off.
func TestDiffPanelBesideAnEmptyScreenIsCutOff(t *testing.T) {
	screen := "                                                            \u25021 file changed +1\n" +
		"                                                            \u2502\n" +
		"                                                            \u2502new.ts       (untracked)\n" +
		"                                                            \u2502\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\n" +
		"                                                            \u2502new.ts         [ ask ]\n" +
		"                                                            \u2502\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\n" +
		"                                                            \u2502New file not yet staged.\n" +
		"                                                            \u2502\n" +
		"                                                            \u2502\n" +
		" Do you want to proceed?                                    \u2502\n" +
		" \u276f 1. Yes                                                   \u2502bun\n" +
		"   2. No                                                    \u2502\n" +
		"                                                            \u2502\n" +
		" Esc to cancel                                              \u2502\n" +
		"                                                            \u2502\n" +
		"                                                            \u2502\n" +
		"                                                            \u2502\n" +
		"                                                            \u2502\n"
	p := ParsePrompt(screen)
	if p == nil || p.Question == nil || *p.Question != "Do you want to proceed?" {
		t.Fatalf("question: %+v", p)
	}
	if len(p.Options) != 2 || p.Options[0].Label != "Yes" || p.Options[1].Label != "No" {
		t.Fatalf("options: %+v", p.Options)
	}
}
