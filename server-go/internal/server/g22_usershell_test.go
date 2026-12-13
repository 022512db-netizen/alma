package server

import "testing"

// The account's login shell is the default of a person's terminal tab
// when $SHELL is missing (Discord: littlepoint).
func TestG22PasswdShell(t *testing.T) {
	passwd := "root:x:0:0:root:/root:/bin/bash\nme:x:1000:1000::/home/me:/usr/bin/fish\nbad:x:1001:1001::/home/b:nologin\n"
	if got := passwdShell(passwd, "1000"); got != "/usr/bin/fish" {
		t.Errorf("1000: %q", got)
	}
	if got := passwdShell(passwd, "1001"); got != "" {
		t.Errorf("relative shell: %q", got)
	}
	if got := passwdShell(passwd, "7"); got != "" {
		t.Errorf("missing uid: %q", got)
	}
}
