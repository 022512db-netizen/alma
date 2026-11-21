//go:build darwin

package darwin

import "testing"

// The open panel's filters resolve "app" to the application bundle type,
// so .app bundles can be chosen (they were greyed out when the type was
// looked up as data), and plain extensions still resolve as before.
func TestDialogContentTypes(t *testing.T) {
	load()
	withPool(func() {
		want := map[string]string{
			"app": "com.apple.application-bundle",
			"png": "public.png",
			"txt": "public.plain-text",
		}
		for ext, uti := range want {
			ts := contentTypes([]string{ext})
			if len(ts) != 1 {
				t.Fatalf("%s: %d types", ext, len(ts))
			}
			if got := goString(send(ts[0], "identifier")); got != uti {
				t.Errorf("%s: got %s, want %s", ext, got, uti)
			}
		}
	})
}
