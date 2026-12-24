package toolmodel

import (
	"database/sql"
	"time"
)

// Limits of network.toolModelTimeout, normalizeLlmTimer's
// (electron/network.ts), for a value stored before it was clamped.
const (
	minCallTimeout = 10 * time.Second
	maxCallTimeout = time.Hour
)

// CallTimeout is how long one background call to the tool model may take:
// network.toolModelTimeout (ms) when the user set it, else def, the call's
// own limit (electron/network.ts toolModelTimeoutMs). A slow tool model was
// cut off by the fixed limits: the tokens were spent and the answer thrown
// away (Discord: saber_er). The waits a reply sits through have their own
// setting, chat.autoSelectWaitSeconds.
func CallTimeout(db *sql.DB, def time.Duration) time.Duration {
	if db == nil {
		return def
	}
	v, err := Setting(db, "network", "toolModelTimeout")
	if err != nil {
		return def
	}
	ms, ok := v.(float64)
	if !ok || !(ms > 0) {
		return def
	}
	if ms >= float64(maxCallTimeout/time.Millisecond) {
		return maxCallTimeout
	}
	return max(time.Duration(ms*float64(time.Millisecond)), minCallTimeout)
}
