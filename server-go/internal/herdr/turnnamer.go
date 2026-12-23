package herdr

// The service's naming of agents' turns (index.ts nameNewPanes,
// namePaneTurn, nameActivityTurns, nameTurnForActivity, turnTitle,
// namedTurn): a pane's latest turn read from its transcript and named by
// TurnTitles, for the pane's tab (PaneTurnTitles), the Live Activity and
// notifications.

import (
	"log"
	"math"
	"time"
)

// TurnNamerOptions are what TurnNamer names with.
type TurnNamerOptions struct {
	// Titles is the tool model's queue (nil: no tool model, nothing named).
	Titles *TurnTitles
	// Transcript is prepareTranscript then transcriptFor: the transcript of
	// the agent in a pane and its session; ok false for a lookup error
	// (pane_not_found, no_agent_session, ...), err for a throw.
	Transcript func(paneID string) (t TurnTailReader, session string, ok bool, err error)
	// PaneTurns is the tabs' titles (paneTurns); Redecorate is
	// hub.redecorate, after one changed.
	PaneTurns  *PaneTurnTitles
	Redecorate func()
	// Activity is the Live Activity (nil: none).
	Activity *LiveActivity
	// IsWorking reports whether paneID is currently in working state, so an
	// untitled pane whose transcript has not landed yet can retry naming.
	IsWorking func(paneID string) bool
	// After is setTimeout (nil: time.AfterFunc).
	After func(ms float64, f func()) (stop func())
	// Warn is console.warn (nil: log.Printf).
	Warn func(format string, args ...any)
}

var turnNameRetryMS = []float64{3_000, 6_000, 12_000, 20_000}

// turnReadsAtOnce is how many transcripts naming in the background reads at
// a time. The first snapshot after a start names every agent pane at once,
// and each read holds pages of parsed lines: 462 panes read together took
// 0.5 to 1 GB for titles nothing waits on.
const turnReadsAtOnce = 2

// TurnNamer names panes' turns.
type TurnNamer struct {
	o TurnNamerOptions
	// reads holds a place for each background read under way; those that
	// wait for one get it in the order they asked.
	reads chan struct{}
}

// NewTurnNamer is the service's naming, with o.
func NewTurnNamer(o TurnNamerOptions) *TurnNamer {
	return &TurnNamer{o: o, reads: make(chan struct{}, turnReadsAtOnce)}
}

// latestTurn is ReadLatestTurn; in the background it waits its turn, and a
// notification, which waits only so long for its title, reads right away.
func (n *TurnNamer) latestTurn(t TurnTailReader, background bool) (*LatestTurn, error) {
	if background {
		n.reads <- struct{}{}
		defer func() { <-n.reads }()
	}
	return ReadLatestTurn(t)
}

func (n *TurnNamer) after(ms float64, f func()) {
	if n.o.After != nil {
		n.o.After(ms, f)
		return
	}
	time.AfterFunc(time.Duration(ms*float64(time.Millisecond)), f)
}

func (n *TurnNamer) warn(format string, args ...any) {
	if n.o.Warn != nil {
		n.o.Warn(format, args...)
		return
	}
	log.Printf(format, args...)
}

// NameNewPanes is nameNewPanes: names the latest turn of agent panes seen
// for the first time (or now in another session: the title was the other
// session's); forgets panes that closed.
func (n *TurnNamer) NameNewPanes(snapshot any) {
	if n.o.Titles == nil || n.o.PaneTurns == nil {
		return
	}
	for _, id := range n.o.PaneTurns.Seen(asAnyList(ccGet(snapshot, "panes"))) {
		n.NamePaneTurn(id, 0)
	}
}

// NamePaneTurn is namePaneTurn: names a pane's tab after delayMS, in the
// background, behind every notification. With no tool model's name, the
// user's own ask, rather than "Tab 2".
func (n *TurnNamer) NamePaneTurn(paneID string, delayMS float64) {
	n.namePaneTurnAttempt(paneID, delayMS, 0)
}

func (n *TurnNamer) namePaneTurnAttempt(paneID string, delayMS float64, attempt int) {
	if n.o.Titles == nil {
		return
	}
	n.after(delayMS, func() {
		n.NamedTurnAsync(paneID, math.Inf(1), true, func(title, session string) {
			if title != "" {
				if n.o.PaneTurns != nil && n.o.PaneTurns.Set(paneID, session, title) && n.o.Redecorate != nil {
					n.o.Redecorate()
				}
				return
			}
			if attempt < len(turnNameRetryMS) && n.o.PaneTurns != nil && n.o.PaneTurns.Has(paneID) && n.o.IsWorking != nil && n.o.IsWorking(paneID) {
				n.namePaneTurnAttempt(paneID, turnNameRetryMS[attempt], attempt+1)
			}
		})
	})
}

// NameActivityTurns is nameActivityTurns: names the panes the Live
// Activity lists (they may have been at work before it began).
func (n *TurnNamer) NameActivityTurns(snapshot any) {
	for _, pv := range asAnyList(ccGet(snapshot, "panes")) {
		p := objOf(pv)
		if p == nil {
			continue
		}
		if s := p.Val("agent_status"); s == "working" || s == "blocked" {
			id, _ := p.Val("pane_id").(string)
			n.NameTurnForActivity(id, 0)
		}
	}
}

// NameTurnForActivity is nameTurnForActivity: the Live Activity's row for
// a pane gets its turn's name, when the model has one; nothing waits on it.
func (n *TurnNamer) NameTurnForActivity(paneID string, delayMS float64) {
	if n.o.Titles == nil || n.o.Activity == nil || !n.o.Activity.Active() {
		return
	}
	n.after(delayMS, func() {
		n.TurnTitleAsync(paneID, math.Inf(1), func(title string) {
			if title != "" {
				n.o.Activity.SetTurnTitle(paneID, title)
			}
		})
	})
}

// TurnTitleAsync is turnTitle: done gets the name of the latest turn in a
// pane's session, "" to keep the terminal's title (timeoutMS 0: the
// notification's wait).
func (n *TurnNamer) TurnTitleAsync(paneID string, timeoutMS float64, done func(string)) {
	n.NamedTurnAsync(paneID, timeoutMS, false, func(title, _ string) { done(title) })
}

// TurnTitle is TurnTitleAsync, waiting for the answer.
func (n *TurnNamer) TurnTitle(paneID string, timeoutMS float64) string {
	ch := make(chan string, 1)
	n.TurnTitleAsync(paneID, timeoutMS, func(s string) { ch <- s })
	return <-ch
}

// NamedTurnAsync is namedTurn: done gets the name of the latest turn in a
// pane's session and that session's ID ("" for none); with orAsk, the
// user's ask when the model has no name.
func (n *TurnNamer) NamedTurnAsync(paneID string, timeoutMS float64, orAsk bool, done func(title, session string)) {
	if n.o.Titles == nil || n.o.Transcript == nil {
		done("", "")
		return
	}
	t, session, ok, err := n.o.Transcript(paneID)
	if err == nil && !ok {
		done("", "")
		return
	}
	var turn *LatestTurn
	if err == nil {
		turn, err = n.latestTurn(t, math.IsInf(timeoutMS, 1))
	}
	if err != nil {
		n.warn("[herdr] naming %s's turn failed: %v", paneID, err)
		done("", "")
		return
	}
	finish := func(named string) {
		title := named
		if title == "" && orAsk && turn != nil {
			title = AskTitle(turn.Asked)
		}
		if title == "" {
			done("", "")
			return
		}
		done(title, session)
	}
	if turn == nil {
		finish("")
		return
	}
	n.o.Titles.TitleOfAsync(session, turn.ID, turn.Text, timeoutMS, finish)
}
