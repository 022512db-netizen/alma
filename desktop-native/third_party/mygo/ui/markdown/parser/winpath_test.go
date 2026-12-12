package parser

import (
	"strings"
	"testing"
)

// A Windows path keeps the backslash before a punctuation mark: it read
// C:\Users\Administrator.config (yetone/alma-releases#959). Escapes
// outside a path still escape.
func TestWindowsPathBackslashes(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`C:\Users\Administrator\.config\alma`, `<p>C:\Users\Administrator\.config\alma</p>`},
		{`read it as "C:\Users\Administrator\.config\alma\skills\doc-read/templates/viewer.html".`,
			`C:\Users\Administrator\.config\alma\skills\doc-read/templates/viewer.html`},
		{`路径C:\用户\.config\x`, `<p>路径C:\用户\.config\x</p>`},
		{`**C:\Users\me\.ssh**`, `<strong>C:\Users\me\.ssh</strong>`},
		{`D:\_build\#1\[a]`, `<p>D:\_build\#1\[a]</p>`},
		{`\\server\share\.git`, `<p>\\server\share\.git</p>`},
		{`.\scripts\.env`, `<p>.\scripts\.env</p>`},
		{`..\up\.env`, `<p>..\up\.env</p>`},
		{`~\.alma`, `<p>~\.alma</p>`},
		{`%APPDATA%\.alma\x`, `<p>%APPDATA%\.alma\x</p>`},
		// Not paths: escapes.
		{`snake\_case\_name`, `<p>snake_case_name</p>`},
		{`\*not bold\*`, `<p>*not bold*</p>`},
		{`C:\ then \*x\*`, `<p>C:\ then *x*</p>`},
		{`abc:\*x\*`, `<p>abc:*x*</p>`},
		{`a \\ b`, `<p>a \ b</p>`},
		{`100%\*`, `<p>100%*</p>`},
	} {
		d := New(Default)
		d.Set(c.src)
		if got := d.HTML(); !strings.Contains(got, c.want) {
			t.Errorf("%s:\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}
