//go:build darwin

package metal

import "errors"

// gpuFamilyMac2 is MTLGPUFamilyMac2.
const gpuFamilyMac2 = 2002

// Device describes the system's default Metal device.
type Device struct {
	// Name is the device's name, as "Intel Iris Graphics" or "Apple M1".
	Name string
	// Mac2 reports whether it supports the MTLGPUFamilyMac2 family.
	Mac2 bool
}

// DefaultDevice describes the system's default Metal device, which New
// draws with.
func DefaultDevice() (d Device, err error) {
	if err := load(); err != nil {
		return d, err
	}
	pool(func() {
		dev := createDevice() // owned: NS_RETURNS_RETAINED
		if dev == 0 {
			err = errors.New("metal: no device")
			return
		}
		defer release(&dev)
		if p := send(send(dev, "name"), "UTF8String"); p != 0 {
			var b []byte
			for i := uintptr(0); ; i++ {
				c := *(*byte)(ptr(p + i))
				if c == 0 {
					break
				}
				b = append(b, c)
			}
			d.Name = string(b)
		}
		if respondsTo(dev, "supportsFamily:") {
			d.Mac2 = byte(send(dev, "supportsFamily:", gpuFamilyMac2)) != 0
		}
	})
	return d, err
}
