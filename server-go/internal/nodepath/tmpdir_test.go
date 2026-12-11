package nodepath

import "testing"

func TestTmpdir(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	for _, c := range []struct {
		goos string
		env  func(string) string
		want string
	}{
		{"windows", env("TMP", `D:\tmp`, "TEMP", `C:\T\`), `C:\T`},
		{"windows", env("TMP", `C:\`), `C:\`},
		{"windows", env("SystemRoot", `C:\Windows`, "windir", `E:\W`), `C:\Windows\temp`},
		{"windows", env("windir", `E:\W`), `E:\W\temp`},
		{"windows", env(), `undefined\temp`},
		{"darwin", env("TMPDIR", "/var/folders/x/T/", "TMP", "/b"), "/var/folders/x/T"},
		{"linux", env("TEMP", "/c"), "/c"},
		{"linux", env("TMPDIR", "/"), "/"},
		{"linux", env(), "/tmp"},
	} {
		if got := Tmpdir(c.goos, c.env); got != c.want {
			t.Errorf("Tmpdir(%s) = %q, want %q", c.goos, got, c.want)
		}
	}
}
