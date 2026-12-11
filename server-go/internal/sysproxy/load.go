package sysproxy

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"time"
)

// winInet reads the current user's Internet Settings (set on Windows).
var winInet func() (WinInet, error)

// Load reads this machine's proxy settings.
func Load(ctx context.Context) (Config, error) {
	switch runtime.GOOS {
	case "darwin":
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--proxy").Output()
		if err != nil {
			return Config{}, err
		}
		return ParseScutil(string(out)), nil
	case "windows":
		if winInet == nil {
			return Config{}, nil
		}
		w, err := winInet()
		if err != nil {
			return Config{}, err
		}
		return FromWinInet(w), nil
	}
	return FromEnv(os.Getenv), nil
}
