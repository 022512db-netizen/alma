package nodepath

import "testing"

// Goldens from Node 22's path.win32.dirname and join (scratch gen.js).
func TestWin32DirnameJoin(t *testing.T) {
	for _, c := range [][2]string{
		{"C:\\", "C:\\"},
		{"C:\\Users\\t", "C:\\Users"},
		{"C:\\Users\\t\\", "C:\\Users"},
		{"c:", "c:"},
		{"C:x", "C:"},
		{"C:x\\y", "C:x"},
		{"\\\\srv\\share", "\\\\srv\\share"},
		{"\\\\srv\\share\\", "\\\\srv\\share\\"},
		{"\\\\srv\\share\\a\\b", "\\\\srv\\share\\a"},
		{"\\\\srv", "\\"},
		{"\\\\srv\\", "\\"},
		{"\\", "\\"},
		{"\\x", "\\"},
		{"/", "/"},
		{"//", "/"},
		{"///a", "//"},
		{"a", "."},
		{"a\\b", "a"},
		{"a/b//", "a"},
		{".", "."},
		{"..", "."},
		{"", "."},
		{"C:/a/b/", "C:/a"},
		{"\\\\?\\C:\\x", "\\\\?\\C:\\"},
		{"\\\\.\\pipe\\x", "\\\\.\\pipe\\"},
		{"C:\\a\\..\\b", "C:\\a\\.."},
	} {
		if got := Win32Dirname(c[0]); got != c[1] {
			t.Errorf("dirname(%q) = %q, want %q", c[0], got, c[1])
		}
	}
	for _, c := range []struct {
		in   []string
		want string
	}{
		{[]string{"C:\\", "x"}, "C:\\x"},
		{[]string{"C:\\Users\\t", "x"}, "C:\\Users\\t\\x"},
		{[]string{"\\\\srv\\share", "x"}, "\\\\srv\\share\\x"},
		{[]string{"\\\\srv\\share\\", "x"}, "\\\\srv\\share\\x"},
		{[]string{"//srv/share", "x"}, "\\\\srv\\share\\x"},
		{[]string{"///a", "b"}, "\\a\\b"},
		{[]string{"\\\\", "srv", "share"}, "\\srv\\share"},
		{[]string{"", "a"}, "a"},
		{[]string{"", ""}, "."},
		{[]string{"a", "", ".."}, "."},
		{[]string{"C:", "x"}, "C:\\x"},
		{[]string{"C:\\a", "..", "..", "b"}, "C:\\b"},
		{[]string{"\\\\?\\C:\\x", "y"}, "\\\\?\\C:\\x\\y"},
		{[]string{"C:\\a", "b."}, "C:\\a\\b."},
		{[]string{"/", "/x"}, "\\x"},
	} {
		if got := Win32Join(c.in...); got != c.want {
			t.Errorf("join(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
