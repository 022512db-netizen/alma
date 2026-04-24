/**
 * useSmoothStreamContent — smooth streaming by rendering slower than arrival.
 *
 * Core idea: render at ~75% of the token arrival rate so buffer always stays
 * healthy. When the turn ends, drain remaining buffer at high speed.
 * No line-gating, no commit points — just a simple speed ratio.
 */

import { useCallback, useEffect, useRef, useState } from 'react';

export interface StreamDebugInfo {
    targetText: string;
    displayedText: string;
    displayedPoint: number;
    totalChars: number;
    bufferChars: number;
    currentCps: number;
    arrivalCps: number;
    streaming: boolean;
    phase: 'rendering' | 'waiting' | 'flushing' | 'idle';
    /** Number of times the render buffer ran dry during streaming (the metric we're optimizing) */
    renderStalls: number;
    /** Number of API-side token delivery stalls (>300ms gaps, not our fault) */
    apiStalls: number;
    /** Recent render CPS history (last 60 samples, ~1/sec) for sparkline chart */
    cpsHistory: number[];
    /** Recent API arrival TPS history for sparkline chart */
    tpsHistory: number[];
    /** Recent buffer depth history */
    bufferHistory: number[];
}

export interface SmoothStreamResult {
    content: string;
    debug: StreamDebugInfo;
}

const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v));

/** Minimum render speed. 15 CPS for Chinese = 1 char every 67ms, smooth enough
 *  to look like fluid typing rather than individual character "pops". */
const MIN_CPS = 15;
/** Maximum render speed during streaming */
const MAX_CPS = 300;
/** Upper bound for flush speed. Pure safety clamp — the flush target is the
 *  natural streaming pace, not this value. */
const MAX_FLUSH_CPS = 300;
/** EMA smoothing for arrival rate */
const EMA_ALPHA = 0.15;
/** Default CPS before we know the arrival rate */
const DEFAULT_CPS = 50;
/** Skip animation for huge appends */
const LARGE_APPEND = 500;

export function useSmoothStreamContent(content: string, streaming: boolean): SmoothStreamResult {
    const [displayed, setDisplayed] = useState(content);
    const displayedRef = useRef(content);
    const displayedCountRef = useRef([...content].length);

    const targetRef = useRef(content);
    const targetCharsRef = useRef([...content]);
    const targetCountRef = useRef(targetCharsRef.current.length);

    const emaCpsRef = useRef(DEFAULT_CPS);
    const lastInputTsRef = useRef(0);
    const lastInputCountRef = useRef(targetCountRef.current);

    // Track effective throughput: total chars received / total time since first token.
    const streamStartTsRef = useRef(0);
    const streamStartCountRef = useRef(0);

    // Sliding window for instantaneous TPS (last 2 seconds of arrivals)
    const arrivalLogRef = useRef<{ t: number; c: number }[]>([]);

    // Track when rendering actually started (after initial gate passed).
    // The CPS formula uses this instead of streamStartTs, because buffer
    // only grows from when we started rendering, not from first token arrival.
    const renderStartTsRef = useRef(0);

    // API stall tracking
    const stallCountRef = useRef(0);
    // Track the maximum gap (ms) seen between deltas — used to size the buffer target
    const maxGapMsRef = useRef(0);
    // Render stalls: times the buffer ran dry for >100ms while still streaming.
    // Short momentary backlog=0 between React effect updates don't count.
    const renderStallCountRef = useRef(0);
    const wasRenderingRef = useRef(false);
    const bufferEmptySinceRef = useRef(0); // timestamp when buffer first went empty
    const charAccumRef = useRef(0); // fractional character accumulator for sub-1-char-per-frame CPS
    // CPS locked in at the moment streaming ends, so the tail flush continues at
    // the same pace the user was already watching. 0 means "not yet computed".
    const flushCpsRef = useRef(0);

    const currentCpsRef = useRef(0);
    const phaseRef = useRef<StreamDebugInfo['phase']>('idle');
    const [debugInfo, setDebugInfo] = useState<StreamDebugInfo>({
        targetText: '',
        displayedText: '',
        displayedPoint: 0,
        totalChars: 0,
        bufferChars: 0,
        currentCps: 0,
        arrivalCps: DEFAULT_CPS,
        streaming: false,
        phase: 'idle',
        renderStalls: 0,
        apiStalls: 0,
        cpsHistory: [],
        tpsHistory: [],
        bufferHistory: [],
    });
    const debugFrameRef = useRef(0);
    const cpsHistoryRef = useRef<number[]>([]);
    const tpsHistoryRef = useRef<number[]>([]);
    const bufferHistoryRef = useRef<number[]>([]);

    const streamingRef = useRef(streaming);
    streamingRef.current = streaming;

    const rafRef = useRef<number | null>(null);
    const lastFrameTsRef = useRef<number | null>(null);

    const stopLoop = useCallback(() => {
        if (rafRef.current !== null) {
            cancelAnimationFrame(rafRef.current);
            rafRef.current = null;
        }
        lastFrameTsRef.current = null;
    }, []);

    const syncImmediate = useCallback(
        (text: string) => {
            stopLoop();
            const chars = [...text];
            targetRef.current = text;
            targetCharsRef.current = chars;
            targetCountRef.current = chars.length;
            displayedRef.current = text;
            displayedCountRef.current = chars.length;
            setDisplayed(text);
            emaCpsRef.current = DEFAULT_CPS;
            currentCpsRef.current = 0;
            phaseRef.current = 'idle';
            lastInputTsRef.current = performance.now();
            lastInputCountRef.current = chars.length;
            streamStartTsRef.current = 0;
            streamStartCountRef.current = chars.length;
            renderStartTsRef.current = 0;
            arrivalLogRef.current = [];
            stallCountRef.current = 0;
            maxGapMsRef.current = 0;
            renderStallCountRef.current = 0;
            wasRenderingRef.current = false;
            bufferEmptySinceRef.current = 0;
            charAccumRef.current = 0;
            flushCpsRef.current = 0;
            // Publish an 'idle' snapshot so external subscribers (AutoScroll reads
            // phase via streamDebugStore) don't stay stuck on the last tick's
            // 'flushing' value — the loop just stopped, no more ticks will emit.
            setDebugInfo(prev => ({
                ...prev,
                targetText: text,
                displayedText: text,
                displayedPoint: chars.length,
                totalChars: chars.length,
                bufferChars: 0,
                currentCps: 0,
                phase: 'idle',
            }));
        },
        [stopLoop]
    );

    const startLoop = useCallback(() => {
        if (rafRef.current !== null) return;

        const tick = (ts: number) => {
            if (lastFrameTsRef.current === null) {
                lastFrameTsRef.current = ts;
                rafRef.current = requestAnimationFrame(tick);
                return;
            }

            const dt = Math.max(0.001, Math.min((ts - lastFrameTsRef.current) / 1000, 0.05));
            lastFrameTsRef.current = ts;

            const total = targetCountRef.current;
            const cur = displayedCountRef.current;
            const backlog = total - cur;
            const isStreaming = streamingRef.current;

            // Debug update (~10Hz)
            debugFrameRef.current++;
            if (debugFrameRef.current % 6 === 0) {
                const renderCps = Math.round(currentCpsRef.current);
                // Instantaneous TPS from sliding window (last 3 seconds)
                const nowDebug = performance.now();
                const recentArrivals = arrivalLogRef.current;
                let arrCps: number;
                if (recentArrivals.length >= 2) {
                    const windowMs = nowDebug - recentArrivals[0].t;
                    const windowChars = recentArrivals.reduce((sum, a) => sum + a.c, 0);
                    arrCps = windowMs > 100 ? Math.round((windowChars * 1000) / windowMs) : 0;
                } else {
                    arrCps = 0;
                }

                // Record history (keep last 120 samples ≈ 20 seconds at 6-frame intervals)
                cpsHistoryRef.current.push(renderCps);
                tpsHistoryRef.current.push(arrCps);
                bufferHistoryRef.current.push(backlog);
                if (cpsHistoryRef.current.length > 120) cpsHistoryRef.current.shift();
                if (tpsHistoryRef.current.length > 120) tpsHistoryRef.current.shift();
                if (bufferHistoryRef.current.length > 120) bufferHistoryRef.current.shift();

                setDebugInfo({
                    targetText: targetRef.current,
                    displayedText: displayedRef.current,
                    displayedPoint: cur,
                    totalChars: total,
                    bufferChars: backlog,
                    currentCps: renderCps,
                    arrivalCps: arrCps,
                    streaming: isStreaming,
                    phase: phaseRef.current,
                    renderStalls: renderStallCountRef.current,
                    apiStalls: stallCountRef.current,
                    cpsHistory: [...cpsHistoryRef.current],
                    tpsHistory: [...tpsHistoryRef.current],
                    bufferHistory: [...bufferHistoryRef.current],
                });
            }

            if (backlog <= 0) {
                if (!isStreaming) {
                    phaseRef.current = 'idle';
                    currentCpsRef.current = 0;
                    wasRenderingRef.current = false;
                    bufferEmptySinceRef.current = 0;
                    stopLoop();
                    return;
                }
                // Buffer empty while streaming. Only count as a REAL render stall
                // if it's been empty for >100ms (not just a momentary gap between
                // React effect updates which arrive within 1-2 frames).
                const nowStall = performance.now();
                if (wasRenderingRef.current && bufferEmptySinceRef.current === 0) {
                    // Just went empty — record timestamp
                    bufferEmptySinceRef.current = nowStall;
                } else if (bufferEmptySinceRef.current > 0 && nowStall - bufferEmptySinceRef.current > 100) {
                    // Been empty for >100ms — count once, then stop counting until buffer refills
                    renderStallCountRef.current++;
                    console.log(
                        `[Smoother] RENDER_STALL #${renderStallCountRef.current}: empty for ${Math.round(nowStall - bufferEmptySinceRef.current)}ms, total=${total} displayed=${cur}`
                    );
                    bufferEmptySinceRef.current = -1; // sentinel: already counted for this empty period
                }
                wasRenderingRef.current = false;
                phaseRef.current = 'waiting';
                currentCpsRef.current = 0;
                rafRef.current = requestAnimationFrame(tick);
                return;
            }
            // Buffer has content — reset empty tracker
            bufferEmptySinceRef.current = 0;

            // Initial accumulation: wait until buffer can survive the worst gap seen.
            // minBuffer = renderCps × maxGap × safety. At start, renderCps ≈ MIN_CPS.
            const nowMs = performance.now();
            const elapsedSinceStart = streamStartTsRef.current > 0 ? (nowMs - streamStartTsRef.current) / 1000 : 0;
            const neverRenderedYet = cur <= streamStartCountRef.current;
            // Wait for enough buffer to survive 2× the worst gap at MIN_CPS, at least 50 chars
            const minInitialBuffer = Math.max(50, Math.round(MIN_CPS * 2 * Math.max(1.0, (maxGapMsRef.current * 2) / 1000)));
            if (isStreaming && neverRenderedYet && elapsedSinceStart < 5 && backlog < minInitialBuffer) {
                phaseRef.current = 'waiting';
                currentCpsRef.current = 0;
                rafRef.current = requestAnimationFrame(tick);
                return;
            }

            // Record when rendering actually started (gate just passed)
            if (renderStartTsRef.current === 0) {
                renderStartTsRef.current = nowMs;
            }

            // === Direct buffer-constraint CPS ===
            //
            // To survive the worst API gap without stalling:
            //   buffer ≥ cps × maxGap × safety
            //   cps ≤ buffer / (maxGap × safety)
            //
            // Uses ACTUAL buffer depth, not a theoretical time-based estimate.
            // Big buffer → fast render. Small buffer → slow render. No assumptions.
            //
            let cps: number;
            if (!isStreaming) {
                // Lock in a flush CPS exactly once — the first frame after streaming ends.
                // Target = recent arrival rate (last ~3s of stream) — the pace the user
                // was ACTUALLY watching at stream-end. The old total-elapsed calculation
                // (chars / streamElapsedS) tanks for reasoning models: a 10s think-pause
                // followed by a 1s burst of 100 chars yields effectiveCps ≈ 9, so flush
                // crawls for ages. The sliding window captures the burst itself.
                // Snapshotting the instantaneous currentCpsRef would instead spike from
                // final-token safeCps bursts and feel like a sprint.
                if (flushCpsRef.current === 0) {
                    let recentArrivalCps: number;
                    if (arrivalLogRef.current.length >= 2) {
                        const windowMs = nowMs - arrivalLogRef.current[0].t;
                        const windowChars = arrivalLogRef.current.reduce((s, a) => s + a.c, 0);
                        recentArrivalCps = windowMs > 50 ? (windowChars * 1000) / windowMs : 0;
                    } else {
                        recentArrivalCps = 0;
                    }
                    // Fall back to currentCps (active render rate) or ema only if we truly
                    // have no arrival data (e.g. turn ended before any tokens arrived).
                    const naturalCps = recentArrivalCps > 0 ? recentArrivalCps : currentCpsRef.current > 0 ? currentCpsRef.current : emaCpsRef.current;
                    flushCpsRef.current = clamp(naturalCps, MIN_CPS, MAX_FLUSH_CPS);
                    console.log(`[Smoother] FLUSH_LOCK: recentArrival=${recentArrivalCps.toFixed(1)} backlog=${backlog} → ${flushCpsRef.current.toFixed(1)}`);
                }
                cps = flushCpsRef.current;
                phaseRef.current = 'flushing';
            } else {
                // Clear any stale flush snapshot from a previous turn
                if (flushCpsRef.current !== 0) flushCpsRef.current = 0;

                // Arrival-rate estimate from the sliding window of recent appends.
                // This is available from the 2nd append onward, so we get a real
                // number within the first ~100ms of streaming instead of waiting
                // 1 full second for the total-elapsed fallback to kick in.
                //
                // The old code used `charsReceived / streamElapsedS` but fell back
                // to DEFAULT_CPS=50 for the first second — on slower APIs that made
                // the renderer drain at 50 CPS, overshoot true arrival (e.g. 30 CPS),
                // exhaust the buffer, and stall right after warmup released.
                let arrivalCps: number;
                if (arrivalLogRef.current.length >= 2) {
                    const windowMs = nowMs - arrivalLogRef.current[0].t;
                    const windowChars = arrivalLogRef.current.reduce((s, a) => s + a.c, 0);
                    arrivalCps = windowMs > 50 ? (windowChars * 1000) / windowMs : MIN_CPS;
                } else {
                    // Only one sample so far — render conservatively until we know the rate
                    arrivalCps = MIN_CPS;
                }

                // Long-window fallback used only once we have >1s of data and the
                // sliding window would be missing (shouldn't happen, belt-and-suspenders).
                const streamElapsedS = streamStartTsRef.current > 0 ? (nowMs - streamStartTsRef.current) / 1000 : 0;
                const charsReceived = total - streamStartCountRef.current;
                const effectiveCps = streamElapsedS > 1 && charsReceived > 10 ? charsReceived / streamElapsedS : arrivalCps;

                // Default to 500ms gap when no data yet — conservative assumption
                // that prevents draining the buffer before we know the API's behavior
                const maxGapS = Math.max(0.5, maxGapMsRef.current / 1000);

                // Safety margin scales with stall frequency:
                // 0 stalls → 1.5× (minimal margin)
                // 10 stalls → 3.1×
                // 30 stalls → 4.2× (Claude Opus territory)
                // 60 stalls → 5.4×
                // Now that the charAccum fix makes CPS actually work, we don't need
                // extreme SAFETY. The accumulator was the real fix all along.
                const SAFETY = 1.5 + stallCountRef.current * 0.2;

                // Max CPS the buffer can sustain through the worst gap
                const safeCps = backlog / (maxGapS * SAFETY);

                // Don't exceed arrival rate (no point rendering faster than tokens arrive).
                // Use the smaller of instantaneous arrival and long-window effective rate
                // so we match current pace but don't overshoot during a warmup burst.
                const arrivalCap = Math.min(arrivalCps, effectiveCps);
                cps = clamp(Math.min(safeCps, arrivalCap), MIN_CPS, MAX_CPS);

                // Debug: log every 60 frames (~1/sec)
                if (debugFrameRef.current % 60 === 0) {
                    console.log(
                        `[Smoother] backlog=${backlog} maxGap=${Math.round(maxGapS * 1000)}ms SAFETY=${SAFETY.toFixed(1)} safeCps=${safeCps.toFixed(1)} arrCps=${arrivalCps.toFixed(1)} effCps=${effectiveCps.toFixed(1)} → cps=${cps.toFixed(1)} stalls=${stallCountRef.current}`
                    );
                }

                phaseRef.current = 'rendering';
            }

            currentCpsRef.current = cps;
            wasRenderingRef.current = true;

            // Accumulate fractional characters instead of forcing Math.max(1) per frame.
            // At 5 CPS and 60fps: 5/60 = 0.083 chars/frame. Accumulate until >= 1.
            charAccumRef.current += cps * dt;
            const chars = Math.min(Math.floor(charAccumRef.current), backlog);
            if (chars < 1) {
                // Not enough accumulated yet — skip this frame, keep looping
                rafRef.current = requestAnimationFrame(tick);
                return;
            }
            charAccumRef.current -= chars;

            const nextCount = cur + chars;
            const segment = targetCharsRef.current.slice(cur, nextCount).join('');

            if (segment) {
                const next = displayedRef.current + segment;
                displayedRef.current = next;
                displayedCountRef.current = nextCount;
                setDisplayed(next);
            }

            rafRef.current = requestAnimationFrame(tick);
        };

        rafRef.current = requestAnimationFrame(tick);
    }, [stopLoop]);

    // React to content changes
    useEffect(() => {
        const prev = targetRef.current;
        if (content === prev) return;

        if (!content.startsWith(prev)) {
            console.log(`[Smoother] SYNC_IMMEDIATE(not-append): prevLen=${prev.length} newLen=${content.length}`);
            syncImmediate(content);
            return;
        }

        const appended = [...content.slice(prev.length)];
        if (appended.length > LARGE_APPEND) {
            console.log(`[Smoother] SYNC_IMMEDIATE(large-append): ${appended.length} chars`);
            syncImmediate(content);
            return;
        }

        console.log(
            `[Smoother] APPEND: +${appended.length} chars, newTotal=${targetCountRef.current + appended.length}, displayed=${displayedCountRef.current}, backlog=${targetCountRef.current + appended.length - displayedCountRef.current}`
        );
        targetRef.current = content;
        targetCharsRef.current = [...targetCharsRef.current, ...appended];
        targetCountRef.current += appended.length;

        const now = performance.now();

        // Track API gaps
        if (lastInputTsRef.current > 0) {
            const gapMs = now - lastInputTsRef.current;
            if (gapMs > maxGapMsRef.current) maxGapMsRef.current = gapMs;
            if (gapMs > 300) stallCountRef.current++;
        }

        // Log arrival for sliding-window instantaneous TPS
        arrivalLogRef.current.push({ t: now, c: appended.length });
        // Keep only last 3 seconds
        const cutoff = now - 3000;
        while (arrivalLogRef.current.length > 0 && arrivalLogRef.current[0].t < cutoff) {
            arrivalLogRef.current.shift();
        }

        // Record stream start on first append
        if (streamStartTsRef.current === 0) {
            streamStartTsRef.current = now;
            streamStartCountRef.current = targetCountRef.current - appended.length;
        }

        // Update EMA (still used as fallback for first few seconds)
        const deltaChars = targetCountRef.current - lastInputCountRef.current;
        const deltaMs = Math.max(1, now - lastInputTsRef.current);
        if (deltaChars > 0) {
            const instantCps = (deltaChars * 1000) / deltaMs;
            const clamped = clamp(instantCps, MIN_CPS, MAX_CPS * 2);
            emaCpsRef.current = emaCpsRef.current * (1 - EMA_ALPHA) + clamped * EMA_ALPHA;
        }
        lastInputTsRef.current = now;
        lastInputCountRef.current = targetCountRef.current;

        startLoop();
    }, [content, startLoop, syncImmediate]);

    // When streaming ends, reveal everything immediately.
    //
    // The smoother's job is to prevent render-stalls DURING streaming — once the
    // upstream turn ends, any buffered chars should appear instantly. A flush-tail
    // animation hides whatever renders AFTER this text (tool cards especially,
    // which the user expects to see as soon as the model invokes them) because:
    //   1. The text part is no longer the last group, so AutoScroll's follow-
    //      bottom reads smoother.displayedPoint — viewport stays glued to the
    //      slowly-typing tail while the tool card sits below-fold in the DOM.
    //   2. Even if the user could see the tool, animating 500+ buffered chars at
    //      20-50 CPS (recent-arrival pace for reasoning models) takes 10+ seconds.
    useEffect(() => {
        if (!streaming && targetCountRef.current > displayedCountRef.current) {
            syncImmediate(targetRef.current);
        }
    }, [streaming, syncImmediate]);

    useEffect(() => () => stopLoop(), [stopLoop]);

    return { content: displayed, debug: debugInfo };
}
