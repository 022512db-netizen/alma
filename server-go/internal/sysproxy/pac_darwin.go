package sysproxy

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// pacJXA defines the PAC helpers (dnsResolve, isInNet, shExpMatch …) over
// Foundation, runs the script and asks it about each target.
//
//go:embed pac_jxa.js
var pacJXA string

func init() { evalPAC = evalJXA }

// evalJXA runs the script in JavaScriptCore through osascript.
func evalJXA(ctx context.Context, script string, targets [][2]string) ([]string, error) {
	f, err := os.CreateTemp("", "alma-pac-*.js")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(script)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	arg, _ := json.Marshal(targets)
	out, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", pacJXA, f.Name(), string(arg)).Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("%v: %s", err, strings.TrimSpace(string(ee.Stderr)))
		}
		return nil, err
	}
	var res []string
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &res); err != nil {
		return nil, err
	}
	if len(res) != len(targets) {
		return nil, fmt.Errorf("%d answers for %d URLs", len(res), len(targets))
	}
	return res, nil
}
