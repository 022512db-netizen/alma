package subagentprompt

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/winshell"
)

// G298: buildSubagentEnvironmentNote's win32 lines.
func TestG298WindowsEnvironment(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.b.GOOS = "windows"
	sh := winshell.Info{Type: "bash", Path: `C:\Program Files\Git\bin\bash.exe`}
	ok := true
	f.b.WinShell = func(context.Context) (winshell.Info, bool) { return sh, ok }
	for _, c := range []struct {
		sh   winshell.Info
		want string
	}{
		{sh, "\n\n<environment>\nWorking directory: C:\\w\nPlatform: Windows. Bash runs through Git Bash (C:\\Program Files\\Git\\bin\\bash.exe); use POSIX syntax there. " +
			"Git Bash prints drives as /c/Users/... — file tools (Read/Edit/Write/Glob/Grep) accept that spelling as well as C:\\Users\\...; " +
			"relative paths resolve against the working directory.\n</environment>"},
		{winshell.Info{Type: "powershell", Path: `C:\Program Files\PowerShell\7\pwsh.exe`},
			"\n\n<environment>\nWorking directory: C:\\w\nPlatform: Windows. Bash runs through PowerShell 7 (C:\\Program Files\\PowerShell\\7\\pwsh.exe); use PowerShell syntax there.\n</environment>"},
		{winshell.Info{Type: "powershell", Path: "powershell.exe"},
			"\n\n<environment>\nWorking directory: C:\\w\nPlatform: Windows. Bash runs through Windows PowerShell 5.1 (powershell.exe); use PowerShell syntax there.\n</environment>"},
	} {
		sh = c.sh
		got, err := f.b.environment(ctx, `C:\w`)
		if err != nil || got != c.want {
			t.Errorf("env %q %v\nwant %q", got, err, c.want)
		}
	}
	ok = false
	if _, err := f.b.environment(ctx, `C:\w`); err != ErrNode {
		t.Errorf("unknown shell: %v", err)
	}
}
