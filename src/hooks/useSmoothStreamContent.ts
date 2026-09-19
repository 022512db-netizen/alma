/**
 * useSmoothStreamContent — smooth streaming by rendering slower than arrival.
 *
 * Core idea: render at ~75% of the token arrival rate so buffer always stays
 * healthy. When the turn ends, drain remaining buffer at high speed.
 * No line-gating, no commit points — just a simple speed ratio.
 */

import { useCallback, useEffect, useRef, useState } from 'react';
import { updateStreamDebug } from '@/lib/streamDebugStore';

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
    isAnimating: boolean;
}

const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v));

/** Minimum render speed. 15 CPS for Chinese = 1 char every 67ms, smooth enough
 *  to look like fluid typing rather than individual character "pops". */
const MIN_CPS = 15;
/** Maximum render speed during streaming */
const MAX_CPS = 300;
/** EMA smoothing for arrival rate */
const EMA_ALPHA = 0.15;
/** Default CPS before we know the arrival rate */
const DEFAULT_CPS = 50;
/** Skip animation for huge appends */
const LARGE_APPEND = 500;
/** Let the post-generation tail finish naturally instead of popping in. */
const FLUSH_MAX_SECONDS = 4;
const FLUSH_SPEEDUP = 1.25;
const MIN_FLUSH_CPS = 18;
/**
 * Ceiling for the natural-pace flush. It is NOT a ceiling on the catch-up
 * rate: a provider faster than MAX_CPS leaves the smoother with a backlog
 * that grows for the whole reply (20k chars after a minute at 600 CPS), and
 * capping the drain at 90 CPS turned that into minutes of "typing" after the
 * generation had already finished. The backlog always drains within
 * FLUSH_MAX_SECONDS; this cap only shapes the small, ordinary tail.
 */
const MAX_FLUSH_CPS = 90;
const SMOOTHER_DEBUG = false;
/**
 * Minimum spacing between `displayed` commits. Each commit re-renders the
 * markdown pipeline for the growing block (lex → remark → rehype → word-fade
 * spans → React reconcile), a few ms for a long message. Committing on every
 * animation frame of a 120 Hz display doubled that work for no visible gain —
 * the per-word CSS fade already smooths the reveal. 24 ms → ~40 Hz on 120 Hz
 * displays, ~30 Hz on 60 Hz ones. Characters are never lost: the fractional
 * accumulator keeps counting across skipped frames, so the CPS is unchanged.
 */
const MIN_COMMIT_INTERVAL_MS = 24;

const alignSliceEnd = (text: string, end: number): number => {
    if (end <= 0 || end >= text.length) return end;
    const prev = text.charCodeAt(end - 1);
    const next = text.charCodeAt(end);
    // Avoid briefly rendering half of a surrogate pair.
    if (prev >= 0xd800 && prev <= 0xdbff && next >= 0xdc00 && next <= 0xdfff) {
        return end + 1;
    }
    return end;
};

export function useSmoothStreamContent(content: string, streaming: boolean): SmoothStreamResult {
    // Always start displaying at whatever content we mount with. Previously we
    // forced a replay-from-empty for short streams (<=500 chars), but that's
    // wrong on remounts: switching away from a thread mid-generation and back
    // unmounts the Response component, so on return the hook re-initialized
    // with displayed='' and the user watched the same tokens "replay" from the
    // start. Brand-new streams typically mount with content='' (the text part
    // is added empty, then grows via deltas), so the typewriter effect still
    // plays naturally for incoming tokens via the append path below.
    const initialDisplayed = content;
    const [displayed, setDisplayed] = useState(initialDisplayed);
    const displayedRef = useRef(initialDisplayed);
    const displayedCountRef = useRef(initialDisplayed.length);

    const targetRef = useRef(initialDisplayed);
    const targetCountRef = useRef(initialDisplayed.length);
    const [isAnimating, setIsAnimatingState] = useState(false);
    const isAnimatingRef = useRef(isAnimating);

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
    // Catch-up rate of the current post-generation flush; 0 until the flush starts.
    const flushCatchUpCpsRef = useRef(0);

    const currentCpsRef = useRef(0);
    const phaseRef = useRef<StreamDebugInfo['phase']>('idle');
    // Debug snapshots go straight to streamDebugStore (DebugPanel / the
    // useStreamPhase selector subscribe there). They used to live in React
    // state, which re-rendered <Response> — and with it the whole Streamdown
    // tree — ~10-20×/s purely to ferry numbers to a (usually closed) panel.
    const debugInfoRef = useRef<StreamDebugInfo>({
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
    const publishDebug = useCallback((patch: Partial<StreamDebugInfo>) => {
        debugInfoRef.current = { ...debugInfoRef.current, ...patch };
        updateStreamDebug(debugInfoRef.current);
    }, []);
    const debugFrameRef = useRef(0);
    const lastCommitTsRef = useRef(0);
    const cpsHistoryRef = useRef<number[]>([]);
    const tpsHistoryRef = useRef<number[]>([]);
    const bufferHistoryRef = useRef<number[]>([]);

    const streamingRef = useRef(streaming);
    streamingRef.current = streaming;

    const rafRef = useRef<number | null>(null);
    const lastFrameTsRef = useRef<number | null>(null);

    const setIsAnimating = useCallback((next: boolean) => {
        if (isAnimatingRef.current === next) return;
        isAnimatingRef.current = next;
        setIsAnimatingState(next);
    }, []);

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
            targetRef.current = text;
            targetCountRef.current = text.length;
            displayedRef.current = text;
            displayedCountRef.current = text.length;
            setDisplayed(text);
            emaCpsRef.current = DEFAULT_CPS;
            currentCpsRef.current = 0;
            phaseRef.current = 'idle';
            lastInputTsRef.current = performance.now();
            lastInputCountRef.current = text.length;
            streamStartTsRef.current = 0;
            streamStartCountRef.current = text.length;
            renderStartTsRef.current = 0;
            arrivalLogRef.current = [];
            stallCountRef.current = 0;
            maxGapMsRef.current = 0;
            renderStallCountRef.current = 0;
            wasRenderingRef.current = false;
            bufferEmptySinceRef.current = 0;
            charAccumRef.current = 0;
            flushCatchUpCpsRef.current = 0;
            setIsAnimating(false);
            // Publish an 'idle' snapshot so external subscribers (AutoScroll reads
            // phase via streamDebugStore) don't stay stuck on the last tick's
            // 'flushing' value — the loop just stopped, no more ticks will emit.
            publishDebug({
                targetText: text,
                displayedText: text,
                displayedPoint: text.length,
                totalChars: text.length,
                bufferChars: 0,
                currentCps: 0,
                phase: 'idle',
            });
        },
        [publishDebug, setIsAnimating, stopLoop]
    );

    const publishIdleSnapshot = useCallback(() => {
        publishDebug({
            targetText: targetRef.current,
            displayedText: displayedRef.current,
            displayedPoint: displayedCountRef.current,
            totalChars: targetCountRef.current,
            bufferChars: Math.max(0, targetCountRef.current - displayedCountRef.current),
            currentCps: 0,
            streaming: false,
            phase: 'idle',
        });
    }, [publishDebug]);

    const startLoop = useCallback(() => {
        if (rafRef.current !== null) return;
        if (targetCountRef.current > displayedCountRef.current) {
            setIsAnimating(true);
        }

        const tick = (ts: number) => {
            if (lastFrameTsRef.current === null) {
                lastFrameTsRef.current = ts;
                rafRef.current = requestAnimationFrame(tick);
                return;
            }

            // Commit-rate cap: skip this frame entirely (dt keeps accumulating
            // from the last processed frame, so no characters are lost).
            if (ts - lastCommitTsRef.current < MIN_COMMIT_INTERVAL_MS) {
                rafRef.current = requestAnimationFrame(tick);
                return;
            }
            lastCommitTsRef.current = ts;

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

                publishDebug({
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

            if (!isStreaming && backlog <= 0) {
                phaseRef.current = 'idle';
                currentCpsRef.current = 0;
                wasRenderingRef.current = false;
                bufferEmptySinceRef.current = 0;
                setIsAnimating(false);
                publishIdleSnapshot();
                stopLoop();
                return;
            }

            if (backlog <= 0) {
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
                    if (SMOOTHER_DEBUG) {
                        console.log(
                            `[Smoother] RENDER_STALL #${renderStallCountRef.current}: empty for ${Math.round(nowStall - bufferEmptySinceRef.current)}ms, total=${total} displayed=${cur}`
                        );
                    }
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

            if (!isStreaming) {
                phaseRef.current = 'flushing';
                const nowMs = performance.now();
                let recentArrivalCps = DEFAULT_CPS;
                if (arrivalLogRef.current.length >= 2) {
                    const windowMs = nowMs - arrivalLogRef.current[0].t;
                    const windowChars = arrivalLogRef.current.reduce((sum, a) => sum + a.c, 0);
                    if (windowMs > 50) {
                        recentArrivalCps = (windowChars * 1000) / windowMs;
                    }
                }
                const naturalCps = clamp(recentArrivalCps * FLUSH_SPEEDUP, MIN_FLUSH_CPS, MAX_FLUSH_CPS);
                // Sized once from the backlog at flush start so the drain is
                // linear and done in FLUSH_MAX_SECONDS, not an ease-out that
                // recomputes from the shrinking remainder every frame.
                if (flushCatchUpCpsRef.current === 0) {
                    flushCatchUpCpsRef.current = backlog / FLUSH_MAX_SECONDS;
                }
                const cps = Math.max(naturalCps, flushCatchUpCpsRef.current);
                currentCpsRef.current = cps;
                charAccumRef.current += cps * dt;
                const chars = Math.min(Math.floor(charAccumRef.current), backlog);
                if (chars < 1) {
                    rafRef.current = requestAnimationFrame(tick);
                    return;
                }
                charAccumRef.current -= chars;

                const nextCount = alignSliceEnd(targetRef.current, Math.min(cur + chars, total));
                const segment = targetRef.current.slice(cur, nextCount);
                if (segment) {
                    const next = displayedRef.current + segment;
                    displayedRef.current = next;
                    displayedCountRef.current = nextCount;
                    setDisplayed(next);
                }

                if (nextCount >= total) {
                    phaseRef.current = 'idle';
                    currentCpsRef.current = 0;
                    setIsAnimating(false);
                    publishIdleSnapshot();
                    stopLoop();
                    return;
                }

                rafRef.current = requestAnimationFrame(tick);
                return;
            }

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
            const cps = clamp(Math.min(safeCps, arrivalCap), MIN_CPS, MAX_CPS);

            // Debug: log every 60 frames (~1/sec)
            if (SMOOTHER_DEBUG && debugFrameRef.current % 60 === 0) {
                console.log(
                    `[Smoother] backlog=${backlog} maxGap=${Math.round(maxGapS * 1000)}ms SAFETY=${SAFETY.toFixed(1)} safeCps=${safeCps.toFixed(1)} arrCps=${arrivalCps.toFixed(1)} effCps=${effectiveCps.toFixed(1)} → cps=${cps.toFixed(1)} stalls=${stallCountRef.current}`
                );
            }

            phaseRef.current = 'rendering';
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

            const nextCount = alignSliceEnd(targetRef.current, Math.min(cur + chars, total));
            const segment = targetRef.current.slice(cur, nextCount);

            if (segment) {
                const next = displayedRef.current + segment;
                displayedRef.current = next;
                displayedCountRef.current = nextCount;
                setDisplayed(next);
            }

            rafRef.current = requestAnimationFrame(tick);
        };

        rafRef.current = requestAnimationFrame(tick);
    }, [publishDebug, publishIdleSnapshot, setIsAnimating, stopLoop]);

    // React to content changes
    useEffect(() => {
        const prev = targetRef.current;
        if (content === prev) return;

        if (!streaming && targetCountRef.current <= displayedCountRef.current) {
            syncImmediate(content);
            return;
        }

        if (!content.startsWith(prev)) {
            if (SMOOTHER_DEBUG) {
                console.log(`[Smoother] SYNC_IMMEDIATE(not-append): prevLen=${prev.length} newLen=${content.length}`);
            }
            syncImmediate(content);
            return;
        }

        const appendedLength = content.length - prev.length;
        if (appendedLength > LARGE_APPEND) {
            if (SMOOTHER_DEBUG) {
                console.log(`[Smoother] SYNC_IMMEDIATE(large-append): ${appendedLength} chars`);
            }
            syncImmediate(content);
            return;
        }

        if (SMOOTHER_DEBUG) {
            console.log(
                `[Smoother] APPEND: +${appendedLength} chars, newTotal=${targetCountRef.current + appendedLength}, displayed=${displayedCountRef.current}, backlog=${targetCountRef.current + appendedLength - displayedCountRef.current}`
            );
        }
        targetRef.current = content;
        targetCountRef.current = content.length;
        // New text after a flush began (a resumed generation) re-sizes the flush.
        flushCatchUpCpsRef.current = 0;

        const now = performance.now();

        // Track API gaps
        if (lastInputTsRef.current > 0) {
            const gapMs = now - lastInputTsRef.current;
            if (gapMs > maxGapMsRef.current) maxGapMsRef.current = gapMs;
            if (gapMs > 300) stallCountRef.current++;
        }

        // Log arrival for sliding-window instantaneous TPS
        arrivalLogRef.current.push({ t: now, c: appendedLength });
        // Keep only last 3 seconds
        const cutoff = now - 3000;
        while (arrivalLogRef.current.length > 0 && arrivalLogRef.current[0].t < cutoff) {
            arrivalLogRef.current.shift();
        }

        // Record stream start on first append
        if (streamStartTsRef.current === 0) {
            streamStartTsRef.current = now;
            streamStartCountRef.current = targetCountRef.current - appendedLength;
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
    }, [content, startLoop, streaming, syncImmediate]);

    // When streaming ends, finish any buffered tail with a short visible flush.
    //
    // The previous synchronous reveal made the last paragraph pop in at
    // generation completion. This flush is capped to stay brief while preserving
    // the streaming affordance.
    useEffect(() => {
        if (!streaming && targetCountRef.current > displayedCountRef.current) {
            charAccumRef.current = 0;
            startLoop();
        }
    }, [streaming, startLoop]);

    useEffect(() => () => stopLoop(), [stopLoop]);

    // When the window comes back to the foreground after being hidden, RAF was
    // throttled (Electron's default `backgroundThrottling: true` clamps it near
    // 1 fps for occluded windows) while WebSocket deltas kept arriving — so the
    // smoother's `displayed` is far behind `target`. Without intervention, the
    // user would watch a long "streaming replay" of content that already
    // finished generating. Jump straight to the latest target on visibility
    // restore: if generation is over the user sees the final answer
    // immediately; if generation is still in flight, streaming resumes from
    // the current point with no replay of the bits they couldn't have watched
    // anyway.
    useEffect(() => {
        const handleVisibilityChange = () => {
            if (document.visibilityState !== 'visible') return;
            if (targetCountRef.current > displayedCountRef.current) {
                syncImmediate(targetRef.current);
            }
        };
        document.addEventListener('visibilitychange', handleVisibilityChange);
        return () => document.removeEventListener('visibilitychange', handleVisibilityChange);
    }, [syncImmediate]);

    return { content: displayed, isAnimating };
}
