package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/yetone/alma/desktop-native/internal/app"
)

// fa6SelfTestAUMID is `Alma --self-test --aumid`: it stamps the shortcuts
// and sets the AppUserModelID as the app does at start
// (internal/app/fa6_aumid_windows.go) and prints the process's ID.
func fa6SelfTestAUMID() int {
	app.Fa6WindowsIdentity()
	id := app.Fa6ProcessAppUserModelID()
	b, _ := json.Marshal(map[string]any{"ok": true, "aumid": id})
	fmt.Println(string(b))
	if p := os.Getenv("ALMA_SELFTEST_REPORT"); p != "" {
		_ = os.WriteFile(p, append(b, '\n'), 0o644)
	}
	return 0
}
