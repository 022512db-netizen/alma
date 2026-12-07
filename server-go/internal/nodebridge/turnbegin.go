package nodebridge

import "os"

// TurnBeginInGo (G7 part 6; on by default since G24, off with
// ALMA_GO_TURN_BEGIN=0 or ALMA_NODE_GEN_TURN_BEGIN=1, implied by
// ALMA_NODE_GEN_OWNER and _REGISTRY): Go stamps a claimed turn's
// clocks itself. turnStartedAtMs (the floor of this turn's compaction
// indicators) at the entry, after Go's user row and before the send
// reaches Node, which adopts it on its first prepare of the send (a retry
// attempt stamps its own, as Node does); generationRequestedAtMs (the
// time-to-first-token base) when Go's runner takes the turn_run, right
// before Go starts the stream, where Node stamps it before its own.
func TurnBeginInGo() bool {
	return os.Getenv("ALMA_GO_TURN_BEGIN") != "0" && os.Getenv("ALMA_NODE_GEN_TURN_BEGIN") != "1" &&
		os.Getenv("ALMA_NODE_GEN_OWNER") != "1" && os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}
