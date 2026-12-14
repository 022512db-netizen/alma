//go:build !windows

package acp

import "testing"

// ACP agents run in their own session so a kill(0, SIGTERM) from an agent or
// tool subprocess cannot signal alma-server (X: @shenggxhz).
func TestSysProcAttrIsolatesSession(t *testing.T) {
	attr := sysProcAttr()
	if attr == nil || !attr.Setsid {
		t.Fatalf("sysProcAttr() = %+v, want Setsid=true", attr)
	}
}
