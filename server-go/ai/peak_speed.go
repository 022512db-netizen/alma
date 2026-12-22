package ai

import "math"

const peakSpeedWindowMs = 1000.0

type peakSpeedSample struct {
	ms     float64
	weight float64
}

// peakSpeedTracker measures the 1-second sliding-window output peak during a
// single model step and calibrates it against the provider's exact outputTokens
// once the step finishes. Short steps (< 1s streaming span) return nil so tiny
// bursts never produce noisy numbers.
type peakSpeedTracker struct {
	samples      []peakSpeedSample
	head         int
	winWeight    float64
	maxWinWeight float64
	totalWeight  float64
	hasFirst     bool
	firstMs      float64
	lastMs       float64
}

func (p *peakSpeedTracker) Add(ms float64, delta string) {
	w := estimateDeltaTokens(delta)
	if w <= 0 {
		return
	}
	if ms < 0 {
		ms = 0
	}
	if !p.hasFirst {
		p.hasFirst = true
		p.firstMs = ms
		p.lastMs = ms
	} else if ms < p.lastMs {
		ms = p.lastMs
	} else {
		p.lastMs = ms
	}
	p.samples = append(p.samples, peakSpeedSample{ms: ms, weight: w})
	p.winWeight += w
	p.totalWeight += w
	for p.head < len(p.samples) && ms-p.samples[p.head].ms >= peakSpeedWindowMs {
		p.winWeight -= p.samples[p.head].weight
		p.head++
	}
	if p.winWeight < 0 {
		p.winWeight = 0
	}
	if p.winWeight > p.maxWinWeight {
		p.maxWinWeight = p.winWeight
	}
	if p.head > 256 && p.head*2 >= len(p.samples) {
		n := copy(p.samples, p.samples[p.head:])
		p.samples = p.samples[:n]
		p.head = 0
	}
}

// minDecodeWindowMs is the shortest decode window taken as one: output that
// came in a shorter burst (a gateway that buffers, a tool call sent whole)
// is timed over the whole response instead.
const minDecodeWindowMs = 250.0

// DecodeWindowMs is a model call's time spent writing its output: the
// response time less the wait for the first output (prefill, queue), or the
// whole response time when the call has no first-output time or wrote it all
// in one burst. Output speed is taken over it (Discord: xinmm).
func DecodeWindowMs(responseTimeMs float64, timeToFirstOutputMs *float64) float64 {
	if timeToFirstOutputMs != nil {
		if d := responseTimeMs - *timeToFirstOutputMs; d >= minDecodeWindowMs && !math.IsNaN(d) && !math.IsInf(d, 0) {
			return d
		}
	}
	return responseTimeMs
}

// Peak is the busiest second's share of the step's output. It is never below
// the step's average over its decode window (decodeMs): the wait for the
// first token is not counted in either.
func (p *peakSpeedTracker) Peak(outputTokens *int, decodeMs float64) *float64 {
	if !p.hasFirst || p.lastMs-p.firstMs < peakSpeedWindowMs ||
		p.totalWeight <= 0 || p.maxWinWeight <= 0 ||
		outputTokens == nil || *outputTokens <= 0 {
		return nil
	}
	out := float64(*outputTokens)
	peak := (p.maxWinWeight / p.totalWeight) * out
	if decodeMs > 0 {
		if avg := out / (decodeMs / 1000); peak < avg {
			peak = avg
		}
	}
	if math.IsNaN(peak) || math.IsInf(peak, 0) || peak <= 0 {
		return nil
	}
	return new(math.Round(peak*100) / 100)
}

func estimateDeltaTokens(s string) float64 {
	var n float64
	for _, r := range s {
		if isCJKTokenRune(r) {
			n += 1.0
		} else {
			n += 0.25
		}
	}
	return n
}

func isCJKTokenRune(r rune) bool {
	return (r >= 0x3040 && r <= 0x30FF) ||
		(r >= 0x3400 && r <= 0x4DBF) ||
		(r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0xAC00 && r <= 0xD7AF) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0x20000 && r <= 0x2FFFF)
}
