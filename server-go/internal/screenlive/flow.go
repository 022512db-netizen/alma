// Package screenlive is the phone's Screen tab (/ws/screen,
// electron/screen-live.ts) on Go: the live picture of this computer's
// screen and the phone's input on it.
//
// flow.go is electron/screen-frame-flow.ts: how the JPEG picture flows,
// and how often it froze.
//
// A viewer that connects with `ack=1` acks each frame it has drawn
// ({type:'frame_ack', frame: seq}):
//   - at most FlowMaxInFlight frames, FlowMaxInFlightBytes between them,
//     are on their way: the pump skips a capture rather than queue it, so
//     the next frame sent is always the newest;
//   - a frame not acked within FlowAckTimeout counts as lost, so a dropped
//     ack cannot stall the picture;
//   - a slow link takes smaller pictures (FlowTiers), a fast one larger
//     again.
//
// A phone that never acks keeps the socket's own queue under
// FlowNoAckBuffer.
package screenlive

import (
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

const (
	FlowMaxInFlight      = 2
	FlowMaxInFlightBytes = 600_000
	FlowNoAckBuffer      = 256_000
	FlowAckTimeoutMs     = 3_000
)

// FlowTier is a picture size.
type FlowTier struct {
	MaxWidth int
	Quality  float64
}

// FlowTiers are the picture sizes, sharpest first.
var FlowTiers = []FlowTier{
	{1280, 0.55},
	{1024, 0.5},
	{800, 0.45},
	{640, 0.4},
	{480, 0.4},
}

const (
	slowDeliveryMs = 900
	fastDeliveryMs = 300
	// The link's own round trip (a relay's, say) is no sign of a picture too
	// big for it: the quickest recent delivery, up to rttAllowanceMs, is
	// added to both marks. Without it a relay's delay alone stepped the
	// picture down and never let it back up (Discord: Axel Burks).
	rttAllowanceMs = 400
	rttSamples     = 16
	stepDownGapMs  = 2_000
	stepUpGapMs    = 6_000
	// FreezeLogMs: a gap this long or longer is a freeze worth a log line.
	FreezeLogMs = 2_000
)

// FreezeBucketsMs sort the gaps between delivered pictures.
var FreezeBucketsMs = []int64{250, 500, 1_000, 2_000, 5_000, 10_000}

type flight struct {
	at    int64
	bytes int
}

// FrameFlow is the JPEG picture's flow control. Safe for concurrent use.
type FrameFlow struct {
	now func() int64 // ms

	mu            sync.Mutex
	inFlight      map[int64]flight
	acking        bool
	tierIndex     int
	deliveryEwma  float64
	lastDelivery  int64
	tierChangedAt int64
	fastSince     int64
	deliveredAt   int64
	sent, acked   int
	lost, skipped int
	gaps          []int
	worstGap      int64
	recent        []int64
}

// NewFrameFlow: acks, the viewer said it acks (`?ack=1`); now in ms (nil:
// the clock).
func NewFrameFlow(now func() int64, acks bool) *FrameFlow {
	if now == nil {
		now = nowMs
	}
	return &FrameFlow{now: now, acking: acks, inFlight: map[int64]flight{}, gaps: make([]int, len(FreezeBucketsMs)+1)}
}

func nowMs() int64 { return time.Now().UnixMilli() }

// Acks: flow by the phone's acks.
func (f *FrameFlow) Acks() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.acking
}

// Tier is the picture size now.
func (f *FrameFlow) Tier() FlowTier {
	f.mu.Lock()
	defer f.mu.Unlock()
	return FlowTiers[f.tierIndex]
}

// CanSend: may a new frame go out, with the socket's own queue at buffered bytes?
func (f *FrameFlow) CanSend(buffered int) bool {
	if buffered > FlowNoAckBuffer {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.acking {
		return true
	}
	f.expire()
	most := FlowMaxInFlight
	if f.deliveryEwma >= f.slowMark()/2 {
		most = 1
	}
	if len(f.inFlight) >= most {
		return false
	}
	bytes := 0
	for _, fl := range f.inFlight {
		bytes += fl.bytes
	}
	return bytes < FlowMaxInFlightBytes
}

// NoteSent: a frame went out.
func (f *FrameFlow) NoteSent(seq int64, bytes int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent++
	if f.acking {
		f.inFlight[seq] = flight{f.now(), bytes}
	}
}

// NoteSkipped: a capture was taken but not sent.
func (f *FrameFlow) NoteSkipped() {
	f.mu.Lock()
	f.skipped++
	f.mu.Unlock()
}

// Ack: the phone drew frame seq. gapMs > 0 when the gap since the picture
// before it is a freeze worth logging.
func (f *FrameFlow) Ack(seq int64) (gapMs int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.acking = true
	fl, ok := f.inFlight[seq]
	if !ok {
		return 0
	}
	now := f.now()
	for s := range f.inFlight {
		if s <= seq {
			delete(f.inFlight, s)
		}
	}
	f.acked++
	delivery := now - fl.at
	f.lastDelivery = delivery
	if f.deliveryEwma == 0 {
		f.deliveryEwma = float64(delivery)
	} else {
		f.deliveryEwma = f.deliveryEwma*0.7 + float64(delivery)*0.3
	}
	f.adapt(now)
	f.recent = append(f.recent, delivery)
	if len(f.recent) > rttSamples {
		f.recent = f.recent[len(f.recent)-rttSamples:]
	}
	if f.deliveredAt > 0 {
		gap := now - f.deliveredAt
		f.countGap(gap)
		if gap >= FreezeLogMs {
			gapMs = gap
		}
	}
	f.deliveredAt = now
	return gapMs
}

// Pause: the JPEG stopped carrying the picture (the video took over).
func (f *FrameFlow) Pause() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inFlight = map[int64]flight{}
	f.deliveredAt = 0
}

// FlowSnapshot is FrameFlow's numbers.
type FlowSnapshot struct {
	Acking        bool
	InFlight      int
	InFlightBytes int
	Sent, Acked   int
	Lost, Skipped int
	Tier          int
	MaxWidth      int
	Quality       float64
	DeliveryMs    int64
	LastDelivery  int64
	SinceDeliv    int64
	Gaps          []int
	WorstGapMs    int64
}

// Snapshot is the flow's numbers now.
func (f *FrameFlow) Snapshot() FlowSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.now()
	bytes := 0
	for _, fl := range f.inFlight {
		bytes += fl.bytes
	}
	t := FlowTiers[f.tierIndex]
	since := int64(-1)
	if f.deliveredAt > 0 {
		since = now - f.deliveredAt
	}
	return FlowSnapshot{
		Acking: f.acking, InFlight: len(f.inFlight), InFlightBytes: bytes,
		Sent: f.sent, Acked: f.acked, Lost: f.lost, Skipped: f.skipped,
		Tier: f.tierIndex, MaxWidth: t.MaxWidth, Quality: t.Quality,
		DeliveryMs: int64(jsRound(f.deliveryEwma)), LastDelivery: f.lastDelivery, SinceDeliv: since,
		Gaps: append([]int(nil), f.gaps...), WorstGapMs: f.worstGap,
	}
}

// JSON is the snapshot as Node's FlowSnapshot object.
func (s FlowSnapshot) JSON() *jsonx.Object {
	gaps := jsonx.NewObject()
	for i, b := range FreezeBucketsMs {
		gaps.Set(fmt.Sprintf("<%dms", b), s.Gaps[i])
	}
	gaps.Set(fmt.Sprintf(">=%dms", FreezeBucketsMs[len(FreezeBucketsMs)-1]), s.Gaps[len(FreezeBucketsMs)])
	o := jsonx.NewObject()
	o.Set("acking", s.Acking)
	o.Set("inFlight", s.InFlight)
	o.Set("inFlightBytes", s.InFlightBytes)
	o.Set("sent", s.Sent)
	o.Set("acked", s.Acked)
	o.Set("lost", s.Lost)
	o.Set("skipped", s.Skipped)
	o.Set("tier", s.Tier)
	o.Set("maxWidth", s.MaxWidth)
	o.Set("quality", s.Quality)
	o.Set("deliveryMs", s.DeliveryMs)
	o.Set("lastDeliveryMs", s.LastDelivery)
	o.Set("sinceDeliveredMs", s.SinceDeliv)
	o.Set("gaps", gaps)
	o.Set("worstGapMs", s.WorstGapMs)
	return o
}

func (f *FrameFlow) expire() {
	now := f.now()
	if len(f.inFlight) > 0 {
		oldest := int64(math.MaxInt64)
		for _, fl := range f.inFlight {
			if fl.at < oldest {
				oldest = fl.at
			}
		}
		if float64(now-oldest) > f.slowMark() {
			f.stepDown(now)
		}
	}
	// In seq order, as the Map's insertion order.
	seqs := make([]int64, 0, len(f.inFlight))
	for s := range f.inFlight {
		seqs = append(seqs, s)
	}
	sort.Slice(seqs, func(i, j int) bool { return seqs[i] < seqs[j] })
	for _, s := range seqs {
		if now-f.inFlight[s].at < FlowAckTimeoutMs {
			continue
		}
		delete(f.inFlight, s)
		f.lost++
		f.stepDown(now)
	}
}

// rtt: the quickest of the recent deliveries, up to rttAllowanceMs.
func (f *FrameFlow) rtt() float64 {
	if len(f.recent) == 0 {
		return 0
	}
	least := f.recent[0]
	for _, d := range f.recent[1:] {
		least = min(least, d)
	}
	return float64(min(least, rttAllowanceMs))
}

func (f *FrameFlow) slowMark() float64 { return slowDeliveryMs + f.rtt() }

func (f *FrameFlow) adapt(now int64) {
	if f.deliveryEwma > f.slowMark() {
		f.fastSince = 0
		f.stepDown(now)
		return
	}
	if f.deliveryEwma >= fastDeliveryMs+f.rtt() {
		f.fastSince = 0
		return
	}
	if f.fastSince == 0 {
		f.fastSince = now
	}
	if f.tierIndex > 0 && now-f.fastSince >= stepUpGapMs && now-f.tierChangedAt >= stepUpGapMs {
		f.tierIndex--
		f.tierChangedAt = now
		f.fastSince = now
	}
}

func (f *FrameFlow) stepDown(now int64) {
	if f.tierIndex >= len(FlowTiers)-1 || now-f.tierChangedAt < stepDownGapMs {
		return
	}
	f.tierIndex++
	f.tierChangedAt = now
}

func (f *FrameFlow) countGap(gap int64) {
	i := len(FreezeBucketsMs)
	for j, b := range FreezeBucketsMs {
		if gap < b {
			i = j
			break
		}
	}
	f.gaps[i]++
	if gap > f.worstGap {
		f.worstGap = gap
	}
}

// jsRound is Math.round.
func jsRound(x float64) float64 { return math.Floor(x + 0.5) }
