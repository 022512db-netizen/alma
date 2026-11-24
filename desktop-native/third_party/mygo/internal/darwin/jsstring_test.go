//go:build darwin

package darwin

import (
	"strings"
	"testing"
)

// A page that replaced JSON.stringify hands Eval a number or an object;
// reading it must report that, not throw -UTF8String's exception.
func TestJSStringRejectsNonStrings(t *testing.T) {
	load()
	withPool(func() {
		num := send(class("NSNumber"), "numberWithInt:", 42)
		if _, err := jsString(num); err == nil || !strings.Contains(err.Error(), "not a string") {
			t.Fatalf("number: err = %v", err)
		}
		dict := send(class("NSMutableDictionary"), "dictionary")
		if _, err := jsString(dict); err == nil {
			t.Fatal("dictionary: no error")
		}
		if s, err := jsString(nsString(`{"ok":true}`)); err != nil || s != `{"ok":true}` {
			t.Fatalf("string: %q %v", s, err)
		}
		if s, err := jsString(0); err != nil || s != "" {
			t.Fatalf("nil: %q %v", s, err)
		}
	})
}
