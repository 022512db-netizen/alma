package memories

// G404: a tool model that keeps running over the rewrite budget is given a
// rest. Since the 1.5s budget (b05635f47), a tool model that takes 3-5s to
// rewrite (native.log: every one of a day's 82 retrievals ended in "Query
// rewriting took over 1.5s") made each turn wait the full 1.5s for a rewrite
// it then threw away, and paid for the call too. After rewriteRestAfter
// overruns in a row for one tool model, retrieval searches with the user's
// own words for rewriteRestFor; then one rewrite is tried again, and an
// answer in time ends the rest. ALMA_NODE_MEMORY_REWRITE_ALWAYS=1 always
// asks, as Node does.

import (
	"log"
	"os"
	"sync"
	"time"
)

const (
	rewriteRestAfter = 3
	rewriteRestFor   = 30 * time.Minute
)

// rewriteNow is the rest's clock; tests swap it.
var rewriteNow = time.Now

type rewriteStreak struct {
	overruns int
	until    time.Time
}

var rewriteRests = struct {
	mu sync.Mutex
	m  map[string]*rewriteStreak
}{m: map[string]*rewriteStreak{}}

// rewriteResting: the tool model is resting, so the rewrite is not asked.
func rewriteResting(model string) bool {
	if os.Getenv("ALMA_NODE_MEMORY_REWRITE_ALWAYS") == "1" {
		return false
	}
	rewriteRests.mu.Lock()
	defer rewriteRests.mu.Unlock()
	st := rewriteRests.m[model]
	return st != nil && rewriteNow().Before(st.until)
}

// rewriteOutcome records whether the rewrite ran over the budget.
func rewriteOutcome(model string, late bool) {
	rewriteRests.mu.Lock()
	defer rewriteRests.mu.Unlock()
	if !late {
		delete(rewriteRests.m, model)
		return
	}
	st := rewriteRests.m[model]
	if st == nil {
		st = &rewriteStreak{}
		rewriteRests.m[model] = st
	}
	st.overruns++
	if st.overruns >= rewriteRestAfter {
		st.until = rewriteNow().Add(rewriteRestFor)
		log.Printf("[Memory] Query rewriting ran over %s %d times in a row; searching with the original query for %s", rewriteBudget, st.overruns, rewriteRestFor)
	}
}
