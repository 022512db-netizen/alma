package nupdate

import (
	"strings"
	"testing"
)

// Every unix helper leaves its work dir before it relaunches the app and
// removes that dir, or the app inherits a deleted cwd (Discord: 3wann).
func TestUnixHelpersLeaveWorkDir(t *testing.T) {
	for name, s := range map[string]string{"swap": unixHelper, "appimage": k2AppImageHelper, "package": x4PackageHelper} {
		lines := strings.Split(s, "\n")
		if len(lines) < 3 || lines[2] != "cd / || exit 1" {
			t.Errorf("%s helper does not cd / before anything else:\n%s", name, s)
		}
	}
}
