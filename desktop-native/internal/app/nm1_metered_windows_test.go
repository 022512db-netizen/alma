//go:build windows

package app

import "testing"

// GetNetworkConnectivityHint answers on this Windows, without a crash.
func TestNm1HintAnswers(t *testing.T) {
	if err := nm1Hint.Find(); err != nil {
		t.Skipf("no GetNetworkConnectivityHint: %v", err)
	}
	t.Logf("metered: %v", nm1MeteredNow())
}
