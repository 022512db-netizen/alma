//go:build darwin

package metal

import "testing"

func TestDefaultDevice(t *testing.T) {
	d, err := DefaultDevice()
	if err != nil {
		t.Skipf("no Metal device: %v", err)
	}
	if d.Name == "" {
		t.Fatal("the default device has no name")
	}
	t.Logf("%s (Mac2 %v)", d.Name, d.Mac2)
}
