package server

import (
	"log"
	"os"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/herdr"
)

// offerGated are the skills server.ts gives an offer gate
// (skillsManager.setOfferGate): herdr, and board, whose cards run in herdr
// chats. Both read herdrAvailable.
var offerGated = map[string]bool{"herdr": true, "board": true}

// herdrGate is herdrAvailable in Go (herdr.Availability), cached like
// core-setup's binary lookup.
var herdrGate = &herdr.Availability{CacheFor: 5 * time.Second}

// offerGateInGo: ALMA_NODE_GEN_OFFER_GATE=1 (or OWNER / REGISTRY) leaves
// the gate Node's alone, so a turn with no Node body is not built in Go.
func offerGateInGo() bool {
	return os.Getenv("ALMA_NODE_GEN_OFFER_GATE") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// offerGate is the offer of a gated skill (offerGated) for the body. Go
// decides herdrAvailable itself; with Node's body there (nodeHas), its
// answer (nodeOffered) is compared and stays the one used. why != "": the
// body is not built in Go.
func offerGate(threadID, name string, nodeHas, nodeOffered bool, gate func() (bool, string)) (offered bool, why string) {
	lname := strings.ToLower(name)
	if !offerGateInGo() {
		if !nodeHas {
			return false, lname + "'s offer gate (Node's) with no Node body to borrow it from"
		}
		return nodeOffered, ""
	}
	goOffered, decided := gate()
	switch {
	case !nodeHas:
		log.Printf("[GoPrepare] thread %s: %s's offer gate decided in Go (%v: %s)", threadID, lname, goOffered, decided)
		return goOffered, ""
	case goOffered == nodeOffered:
		log.Printf("[GoPrepare] thread %s: %s's offer gate agrees with Go (%v)", threadID, lname, goOffered)
	default:
		log.Printf("[GoPrepare] thread %s: %s's offer gate differs from Go: go %v (%s), node %v", threadID, lname, goOffered, decided, nodeOffered)
	}
	return nodeOffered, ""
}
