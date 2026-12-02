package turnprep

// G7 (d) step 5, the dry driver: whether Go could have prepared a turn
// Node prepared with no frame of Node's. Each frame Node sent with a
// prepareId (turn_analyses, turn_prompt, turn_tools) has its sections
// built in Go and compared (CompareBody); the turn_run is composed in Go
// and compared (CheckCompose). A turn whose every section and key agreed
// is one the idle driver could run Node-less:
//
//	[GoDrive] thread …: Go could drive the turn (<n> sections, <k> keys)
//	[GoDrive] thread …: stays in Node: <reason>; <reason>…
//
// Logs only. Not seen: a frame Node sends none of for the turn (Go's
// driver would have to decide that itself).

import (
	"log"
	"slices"
	"strings"
)

// Drive is one prepareId's section outcomes.
type Drive struct {
	// Frames are the frames whose sections Go built ("analyses",
	// "prompt", "tools"), in arrival order.
	Frames []string
	// Sections counts the sections compared; Misses lists each one that
	// was not built ("<part>: <why>") or did not agree ("<part>: mismatch").
	Sections int
	Misses   []string
	// Gaps are the turn_run keys Go did not compose and Node left out too
	// (composeGaps).
	Gaps []string
}

// Frame notes that Go built frame's sections.
func (d *Drive) Frame(frame string) {
	if !slices.Contains(d.Frames, frame) {
		d.Frames = append(d.Frames, frame)
	}
}

// Note records one section's outcome.
func (d *Drive) Note(o Outcome) {
	d.Sections++
	switch {
	case o.Why != "":
		d.Misses = append(d.Misses, o.Part+": "+o.Why)
	case !o.Agrees && o.Diff != "":
		d.Misses = append(d.Misses, o.Part+": mismatch")
	}
}

// DriveVerdict is whether Go could have driven q's turn, given the
// turn_run's composed outcomes (nil: not composed), and why not.
func DriveVerdict(q *Request, compose []Outcome) (bool, []string) {
	if q == nil {
		return false, []string{"no build"}
	}
	var why []string
	if q.Entered == nil {
		why = append(why, "not a send Go entered")
	}
	for _, f := range []string{"analyses", "prompt", "tools"} {
		if !slices.Contains(q.Drive.Frames, f) {
			why = append(why, f+" sections not built")
		}
	}
	why = append(why, q.Drive.Misses...)
	if compose == nil {
		why = append(why, "turn_run not composed")
	}
	for _, o := range compose {
		switch {
		case o.Why != "":
			why = append(why, "turn_run "+o.Part+": "+o.Why)
		case !o.Agrees:
			why = append(why, "turn_run "+o.Part+": mismatch")
		}
	}
	return len(why) == 0, why
}

// LogDrive logs DriveVerdict's answer.
func LogDrive(q *Request, threadID string, compose []Outcome) {
	ok, why := DriveVerdict(q, compose)
	if ok {
		gaps := ""
		if len(q.Drive.Gaps) > 0 {
			gaps = "; Node leaves out too: " + strings.Join(q.Drive.Gaps, "; ")
		}
		log.Printf("[GoDrive] thread %s: Go could drive the turn (%d sections, %d keys)%s", threadID, q.Drive.Sections, len(compose), gaps)
		return
	}
	log.Printf("[GoDrive] thread %s: stays in Node: %s", threadID, strings.Join(why, "; "))
}
