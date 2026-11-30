package turns

// Run limits (Discord: Lifesign): a turn may cap how long it works and how
// much its model calls cost — settings chat.maxTurnMinutes and
// chat.maxTurnCostUsd, 0 or absent for no cap. A cap is checked between
// steps, so the step that crosses it finishes (its tool results are kept)
// and the turn then ends with turnLimitMessage instead of calling the model
// again; the person sends a message to carry on.

import (
	"context"
	"database/sql"
	"log"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/userwait"
)

// RunLimits are the per-turn caps (0 = none).
type RunLimits struct {
	MaxMinutes float64
	MaxCostUsd float64
}

// ReadRunLimits reads chat.maxTurnMinutes and chat.maxTurnCostUsd from the
// settings row.
func ReadRunLimits(ctx context.Context, db *sql.DB) RunLimits {
	if db == nil {
		return RunLimits{}
	}
	var raw string
	if err := db.QueryRowContext(ctx, `SELECT settings_data FROM app_settings WHERE id = 'default'`).Scan(&raw); err != nil {
		return RunLimits{}
	}
	v, err := jsonx.Parse([]byte(raw))
	if err != nil {
		return RunLimits{}
	}
	o, _ := jsonx.AsObject(v)
	return runLimitsOf(o)
}

func runLimitsOf(settings *jsonx.Object) RunLimits {
	if settings == nil {
		return RunLimits{}
	}
	chat, ok := jsonx.AsObject(settings.Val("chat"))
	if !ok {
		return RunLimits{}
	}
	pos := func(k string) float64 {
		n, ok := chat.Val(k).(float64)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) || n <= 0 {
			return 0
		}
		return n
	}
	return RunLimits{MaxMinutes: pos("maxTurnMinutes"), MaxCostUsd: pos("maxTurnCostUsd")}
}

func (l RunLimits) any() bool { return l.MaxMinutes > 0 || l.MaxCostUsd > 0 }

// modelPrice is a ModelPricing (USD per million tokens).
type modelPrice struct {
	input, output, cacheRead, cacheWrite float64
}

func parseModelPrice(v any) (*modelPrice, bool) {
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil, false
	}
	num := func(k string) float64 {
		n, _ := o.Val(k).(float64)
		if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
			return 0
		}
		return n
	}
	p := &modelPrice{input: num("input"), output: num("output"), cacheRead: num("cacheRead"), cacheWrite: num("cacheWrite")}
	if p.input == 0 && p.output == 0 && p.cacheRead == 0 && p.cacheWrite == 0 {
		return nil, false // unknown or included in a plan: nothing to count
	}
	return p, true
}

func intOf(p *int) float64 {
	if p == nil {
		return 0
	}
	return float64(*p)
}

// cost is one step's usage at p: uncached input at the input price, cache
// reads and writes at theirs (the input price when the model has none).
func (p *modelPrice) cost(u ai.Usage) float64 {
	read, write := intOf(u.InputTokenDetails.CacheReadTokens), intOf(u.InputTokenDetails.CacheWriteTokens)
	fresh := intOf(u.InputTokenDetails.NoCacheTokens)
	if u.InputTokenDetails.NoCacheTokens == nil {
		fresh = math.Max(0, intOf(u.InputTokens)-read-write)
	}
	readPrice, writePrice := p.cacheRead, p.cacheWrite
	if readPrice == 0 {
		readPrice = p.input
	}
	if writePrice == 0 {
		writePrice = p.input
	}
	return (fresh*p.input + read*readPrice + write*writePrice + intOf(u.OutputTokens)*p.output) / 1_000_000
}

// turnLimits tracks one turn against its RunLimits.
type turnLimits struct {
	lim   RunLimits
	price *modelPrice
	wait  userwait.StateFunc
	now   func() time.Time

	start       time.Time
	waitAtStart time.Duration

	mu    sync.Mutex
	prior float64 // the cost of the turn's finished streamText calls
	hit   string  // the message, once a cap was reached
}

func newTurnLimits(lim RunLimits, price *modelPrice, wait userwait.StateFunc, now func() time.Time) *turnLimits {
	if now == nil {
		now = time.Now
	}
	l := &turnLimits{lim: lim, price: price, wait: wait, now: now, start: now()}
	if wait != nil {
		_, l.waitAtStart = wait()
	}
	return l
}

// active is the turn's time so far, less the time it waited on its user
// (an approval card, a question).
func (l *turnLimits) active() time.Duration {
	d := l.now().Sub(l.start)
	if l.wait != nil {
		_, total := l.wait()
		d -= total - l.waitAtStart
	}
	return d
}

func (l *turnLimits) stepsCost(steps []*ai.StepResult) float64 {
	if l.price == nil {
		return 0
	}
	sum := 0.0
	for _, s := range steps {
		if s != nil {
			sum += l.price.cost(s.Usage)
		}
	}
	return sum
}

// reached is the stop condition: true once a cap is reached after the
// steps of the running call.
func (l *turnLimits) reached(steps []*ai.StepResult) bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hit != "" {
		return true
	}
	if l.lim.MaxMinutes > 0 {
		if l.active() >= time.Duration(l.lim.MaxMinutes*float64(time.Minute)) {
			l.hit = turnLimitMessage("time")
			return true
		}
	}
	if l.lim.MaxCostUsd > 0 && l.price != nil {
		if l.prior+l.stepsCost(steps) >= l.lim.MaxCostUsd {
			l.hit = turnLimitMessage("cost")
			return true
		}
	}
	return false
}

// endCall adds a finished call's steps to the turn's cost.
func (l *turnLimits) endCall(steps []*ai.StepResult) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.prior += l.stepsCost(steps)
	l.mu.Unlock()
}

// restart begins the caps again: the person sent a message mid-turn.
func (l *turnLimits) restart() {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.start, l.prior, l.hit = l.now(), 0, ""
	if l.wait != nil {
		_, l.waitAtStart = l.wait()
	}
	l.mu.Unlock()
}

// message is the reached cap's message ("" while none is).
func (l *turnLimits) message() string {
	if l == nil {
		return ""
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.hit
}

// turnLimitErrorName names the turn's end at a cap: never retried.
const turnLimitErrorName = "TurnLimitError"

// turnLimitMessage is the turn's end once a cap is reached. It carries no
// numbers: a limit of 500 would read as an HTTP 500 to the retry rules.
func turnLimitMessage(kind string) string {
	what := "time"
	if kind == "cost" {
		what = "cost"
	}
	return "This turn reached its " + what + " limit (Settings → Chat → Advanced), so Alma ended it here. The work so far is kept: send a message to continue."
}

// runLimits is the turn's caps, nil when none is set (or for a subagent,
// whose time and cost are its parent turn's).
func (t *turn) runLimits() *turnLimits {
	if t.r == nil || t.r.DB == nil || t.p == nil || strings.HasPrefix(t.p.TurnID, "subagent:") {
		return nil
	}
	lim := ReadRunLimits(t.ctx, t.r.DB())
	if !lim.any() {
		return nil
	}
	var price *modelPrice
	if lim.MaxCostUsd > 0 && t.r.Pricing != nil {
		ctx, cancel := context.WithTimeout(t.ctx, 5*time.Second)
		price, _ = parseModelPrice(t.r.Pricing(ctx, t.p.ProviderID+":"+t.p.ModelID))
		cancel()
		if price == nil {
			log.Printf("[turns] turn %s: no price for %s:%s, its cost cap does not apply", t.p.TurnID, t.p.ProviderID, t.p.ModelID)
		}
	}
	return newTurnLimits(lim, price, t.userWait(), nil)
}
