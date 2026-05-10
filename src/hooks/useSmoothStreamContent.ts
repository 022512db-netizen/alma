/**
 * useSmoothStreamContent — smooth streaming by rendering slower than arrival.
 *
 * Core idea: render at ~75% of the token arrival rate so buffer always stays
 * healthy. By default the turn tail drains at high speed; callers that need
 * exact post-stream layout can choose an immediate final reveal.
 * No line-gating, no commit points — just a simple speed ratio.
 */

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';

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
    isAnimating: boolean;
}

export interface SmoothStreamOptions {
    /**
     * When disabled, the hook returns `content` directly and syncs internal
     * state back to it. Use this for completed/history messages so scroll
     * restoration always sees the real rendered height.
     */
    enabled?: boolean;
    /**
     * `smooth` preserves the old short tail animation after streaming ends.
     * `immediate` reveals the final content synchronously when streaming stops.
     */
    flushOnStop?: 'smooth' | 'immediate';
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
const MAX_FLUSH_CPS = 90;
const INITIAL_BUFFER_MIN_CHARS = 16;
const INITIAL_BUFFER_MAX_CHARS = 36;
const INITIAL_BUFFER_MAX_WAIT_SECONDS = 0.85;
const WORD_CHUNK_LOOKAHEAD_CHARS = 18;
const SMOOTHER_DEBUG = false;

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

const isSoftWordBoundaryCode = (code: number): boolean => {
    // Whitespace and common punctuation. CJK punctuation is expressed as code
    // points so the source stays ASCII while still treating Chinese text well.
    return (
        code <= 0x20 ||
        code === 0x22 ||
        code === 0x27 ||
        code === 0x29 ||
        code === 0x2c ||
        code === 0x2e ||
        code === 0x3a ||
        code === 0x3b ||
        code === 0x3f ||
        code === 0x5d ||
        code === 0x7d ||
        code === 0x3001 ||
        code === 0x3002 ||
        code === 0xff0c ||
        code === 0xff1a ||
        code === 0xff1b ||
        code === 0xff1f ||
        code === 0xff01
    );
};

const alignWordChunkEnd = (text: string, start: number, end: number, total: number): number => {
    const alignedEnd = alignSliceEnd(text, end);
    if (alignedEnd <= start || alignedEnd >= total) return alignedEnd;

    const maxLookahead = Math.min(total, alignedEnd + WORD_CHUNK_LOOKAHEAD_CHARS);
    for (let i = alignedEnd; i < maxLookahead; i++) {
        const code = text.charCodeAt(i);
        if (code >= 0xd800 && code <= 0xdbff) {
            i++;
            continue;
        }
        if (isSoftWordBoundaryCode(code)) {
            return alignSliceEnd(text, i + 1);
        }
    }

    return alignedEnd;
};

const isEscaped = (text: string, index: number): boolean => {
    let slashCount = 0;
    for (let i = index - 1; i >= 0 && text.charCodeAt(i) === 0x5c; i--) {
        slashCount++;
    }
    return slashCount % 2 === 1;
};

const findUnescaped = (text: string, char: string, from: number): number => {
    for (let i = from; i < text.length; i++) {
        if (text[i] === char && !isEscaped(text, i)) return i;
    }
    return -1;
};

const findMarkdownLinkEnd = (text: string, bracketIndex: number): number | null => {
    const closeBracket = findUnescaped(text, ']', bracketIndex + 1);
    if (closeBracket === -1) return null;

    const next = text[closeBracket + 1];
    if (next === '(') {
        const closeParen = findUnescaped(text, ')', closeBracket + 2);
        return closeParen === -1 ? null : closeParen + 1;
    }

    if (next === '[') {
        const closeRef = findUnescaped(text, ']', closeBracket + 2);
        return closeRef === -1 ? null : closeRef + 1;
    }

    return closeBracket + 1;
};

const alignStreamingMarkdownLinkEnd = (text: string, start: number, end: number, total: number): number => {
    const scanStart = Math.max(start, end - 600);

    for (let i = scanStart; i < Math.min(end, total); i++) {
        if (text[i] !== '[' || isEscaped(text, i)) continue;

        const linkStart = i > 0 && text[i - 1] === '!' && !isEscaped(text, i - 1) ? i - 1 : i;
        const linkEnd = findMarkdownLinkEnd(text, i);
        if (linkEnd === null) {
            return Math.max(start, linkStart);
        }

        const closeBracket = findUnescaped(text, ']', i + 1);
        const maybeLink = closeBracket !== -1 && (text[closeBracket + 1] === '(' || text[closeBracket + 1] === '[');
        if (!maybeLink) continue;
        if (linkEnd > end) {
            return linkEnd <= total ? linkEnd : Math.max(start, linkStart);
        }
    }

    return end;
};

export function useSmoothStreamContent(content: string, streaming: boolean, options: SmoothStreamOptions = {}): SmoothStreamResult {
    const enabled = options.enabled ?? true;
    const flushOnStop = options.flushOnStop ?? 'smooth';
    const shouldBufferContent = enabled && (streaming || flushOnStop === 'smooth');
    const effectiveStreaming = enabled && streaming;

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

    const streamingRef = useRef(effectiveStreaming);
    streamingRef.current = effectiveStreaming;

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
            setIsAnimating(false);
            // Publish an 'idle' snapshot so external subscribers (AutoScroll reads
            // phase via streamDebugStore) don't stay stuck on the last tick's
            // 'flushing' value — the loop just stopped, no more ticks will emit.
            setDebugInfo(prev => ({
                ...prev,
                targetText: text,
                displayedText: text,
                displayedPoint: text.length,
                totalChars: text.length,
                bufferChars: 0,
                currentCps: 0,
                phase: 'idle',
            }));
        },
        [setIsAnimating, stopLoop]
    );

    const publishIdleSnapshot = useCallback(() => {
        setDebugInfo(prev => ({
            ...prev,
            targetText: targetRef.current,
            displayedText: displayedRef.current,
            displayedPoint: displayedCountRef.current,
            totalChars: targetCountRef.current,
            bufferChars: Math.max(0, targetCountRef.current - displayedCountRef.current),
            currentCps: 0,
            streaming: false,
            phase: 'idle',
        }));
    }, []);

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
                const naturalCps = Math.max(MIN_FLUSH_CPS, recentArrivalCps * FLUSH_SPEEDUP);
                const catchUpCps = backlog / FLUSH_MAX_SECONDS;
                const cps = clamp(Math.max(naturalCps, catchUpCps), MIN_FLUSH_CPS, MAX_FLUSH_CPS);
                currentCpsRef.current = cps;
                charAccumRef.current += cps * dt;
                const chars = Math.min(Math.floor(charAccumRef.current), backlog);
                if (chars < 1) {
                    rafRef.current = requestAnimationFrame(tick);
                    return;
                }

                const nextCount = alignWordChunkEnd(targetRef.current, cur, Math.min(cur + chars, total), total);
                charAccumRef.current = Math.max(0, charAccumRef.current - (nextCount - cur));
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

            // Initial accumulation: collect a short runway, then start rendering.
            // Waiting for a large buffer avoids stalls, but visually reads as a
            // stall itself. Keep the startup gate brief and let the buffer-aware
            // CPS below slow down if the upstream stream is sparse.
            const nowMs = performance.now();
            const elapsedSinceStart = streamStartTsRef.current > 0 ? (nowMs - streamStartTsRef.current) / 1000 : 0;
            const neverRenderedYet = cur <= streamStartCountRef.current;
            const initialBufferByGap = Math.round(MIN_CPS * Math.max(0.45, (maxGapMsRef.current * 1.25) / 1000));
            const minInitialBuffer = clamp(initialBufferByGap, INITIAL_BUFFER_MIN_CHARS, INITIAL_BUFFER_MAX_CHARS);
            if (isStreaming && neverRenderedYet && elapsedSinceStart < INITIAL_BUFFER_MAX_WAIT_SECONDS && backlog < minInitialBuffer) {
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
            const sustainableCps = Math.min(safeCps, arrivalCap);
            const cps = sustainableCps >= MIN_CPS ? clamp(sustainableCps, MIN_CPS, MAX_CPS) : clamp(sustainableCps, 1, MIN_CPS);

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

            const wordEnd = alignWordChunkEnd(targetRef.current, cur, Math.min(cur + chars, total), total);
            const nextCount = alignStreamingMarkdownLinkEnd(targetRef.current, cur, wordEnd, total);
            if (nextCount <= cur) {
                phaseRef.current = 'waiting';
                currentCpsRef.current = 0;
                rafRef.current = requestAnimationFrame(tick);
                return;
            }
            charAccumRef.current = Math.max(0, charAccumRef.current - (nextCount - cur));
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
    }, [publishIdleSnapshot, setIsAnimating, stopLoop]);

    // React to content changes
    useEffect(() => {
        if (!enabled) {
            if (targetRef.current !== content || displayedRef.current !== content || rafRef.current !== null) {
                syncImmediate(content);
            }
            return;
        }

        const prev = targetRef.current;
        if (content === prev) return;

        if (!streaming && flushOnStop === 'immediate') {
            syncImmediate(content);
            return;
        }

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
    }, [content, enabled, flushOnStop, startLoop, streaming, syncImmediate]);

    // When streaming ends, finish any buffered tail with a short visible flush.
    //
    // The previous synchronous reveal made the last paragraph pop in at
    // generation completion. This flush is capped to stay brief while preserving
    // the streaming affordance.
    useEffect(() => {
        if (!enabled) return;
        if (!streaming && targetCountRef.current > displayedCountRef.current) {
            if (flushOnStop === 'immediate') {
                syncImmediate(targetRef.current);
                return;
            }
            charAccumRef.current = 0;
            startLoop();
        }
    }, [enabled, flushOnStop, streaming, startLoop, syncImmediate]);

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
        if (!enabled) return;
        const handleVisibilityChange = () => {
            if (document.visibilityState !== 'visible') return;
            if (targetCountRef.current > displayedCountRef.current) {
                syncImmediate(targetRef.current);
            }
        };
        document.addEventListener('visibilitychange', handleVisibilityChange);
        return () => document.removeEventListener('visibilitychange', handleVisibilityChange);
    }, [enabled, syncImmediate]);

    const visibleDebug: StreamDebugInfo = useMemo(
        () =>
            shouldBufferContent
                ? debugInfo
                : {
                      ...debugInfo,
                      targetText: content,
                      displayedText: content,
                      displayedPoint: content.length,
                      totalChars: content.length,
                      bufferChars: 0,
                      currentCps: 0,
                      streaming: false,
                      phase: 'idle',
                  },
        [content, debugInfo, shouldBufferContent]
    );

    return {
        content: shouldBufferContent ? displayed : content,
        debug: visibleDebug,
        isAnimating: shouldBufferContent ? isAnimating : false,
    };
}
