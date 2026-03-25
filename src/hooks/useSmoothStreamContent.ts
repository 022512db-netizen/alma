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
}

export interface SmoothStreamResult {
    content: string;
    debug: StreamDebugInfo;
}

const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v));

/** Render at this fraction of the arrival rate — slower so buffer absorbs API stalls.
 *  GPT-5.4 Chinese has gaps up to 2.4s between token bursts. We need enough buffer
 *  to keep rendering smoothly through those gaps. 0.6 means buffer grows at 40% of
 *  arrival rate, giving ~3-5s of runway after 10s of streaming. */
const SPEED_RATIO = 0.6;
/** Minimum render speed (initial warmup speed — lower = more buffer built early) */
const MIN_CPS = 12;
/** Maximum render speed during streaming */
const MAX_CPS = 300;
/** Speed for flushing after turn ends */
const FLUSH_CPS = 350;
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

    // Stall penalty: count gaps > 300ms. More stalls → slower render to build bigger buffer.
    // Ollama (0 stalls) → no penalty. GPT-5.4 CN (14 stalls) → big penalty.
    // Claude Opus 4.6 (63 stalls) → max penalty.
    const stallCountRef = useRef(0);
    // Render stalls: times the buffer ran dry while still streaming (our key metric)
    const renderStallCountRef = useRef(0);
    const wasRenderingRef = useRef(false);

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
    });
    const debugFrameRef = useRef(0);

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
            stallCountRef.current = 0;
            renderStallCountRef.current = 0;
            wasRenderingRef.current = false;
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
                setDebugInfo({
                    targetText: targetRef.current,
                    displayedText: displayedRef.current,
                    displayedPoint: cur,
                    totalChars: total,
                    bufferChars: backlog,
                    currentCps: Math.round(currentCpsRef.current),
                    arrivalCps:
                        streamStartTsRef.current > 0
                            ? Math.round((total - streamStartCountRef.current) / Math.max(0.1, (performance.now() - streamStartTsRef.current) / 1000))
                            : Math.round(emaCpsRef.current),
                    streaming: isStreaming,
                    phase: phaseRef.current,
                    renderStalls: renderStallCountRef.current,
                    apiStalls: stallCountRef.current,
                });
            }

            if (backlog <= 0) {
                if (!isStreaming) {
                    phaseRef.current = 'idle';
                    currentCpsRef.current = 0;
                    wasRenderingRef.current = false;
                    stopLoop();
                    return;
                }
                // Buffer ran dry while streaming — this is a RENDER STALL
                if (wasRenderingRef.current) {
                    renderStallCountRef.current++;
                    wasRenderingRef.current = false;
                }
                phaseRef.current = 'waiting';
                currentCpsRef.current = 0;
                rafRef.current = requestAnimationFrame(tick);
                return;
            }

            // Initial accumulation: don't start rendering until we have enough buffer.
            // Claude Opus 4.6 sends 1 delta per 500ms (~19 chars each).
            // Wait for at least ~40 chars before starting to render,
            // so the buffer can survive the 500ms gap to the next delta.
            // Only apply this gate in the first 3 seconds of streaming.
            const nowMs = performance.now();
            const elapsedSinceStart = streamStartTsRef.current > 0 ? (nowMs - streamStartTsRef.current) / 1000 : 0;
            const neverRenderedYet = cur <= streamStartCountRef.current;
            if (isStreaming && neverRenderedYet && elapsedSinceStart < 3 && backlog < 40) {
                phaseRef.current = 'waiting';
                currentCpsRef.current = 0;
                rafRef.current = requestAnimationFrame(tick);
                return;
            }

            // Compute CPS using EFFECTIVE THROUGHPUT (total chars / total time).
            // Start slow and linearly ramp up over WARMUP_S seconds:
            //   t=0 → MIN_CPS (conservative, builds buffer fast)
            //   t=WARMUP_S → effectiveThroughput * SPEED_RATIO (steady state)
            // This ensures the first few seconds build a healthy buffer before
            // speeding up, avoiding early stalls from API gaps.
            let cps: number;
            if (!isStreaming) {
                cps = FLUSH_CPS;
                phaseRef.current = 'flushing';
            } else {
                const now = performance.now();
                const elapsedS = streamStartTsRef.current > 0 ? (now - streamStartTsRef.current) / 1000 : 0;
                const charsReceived = total - streamStartCountRef.current;

                // Effective throughput (includes API stalls)
                const effectiveCps = elapsedS > 1 && charsReceived > 10 ? charsReceived / elapsedS : DEFAULT_CPS;

                // Stall penalty: each stall reduces speed ratio by 0.08, up to 75% reduction.
                // Ollama (0 stalls): ratio = 0.6
                // GPT-5.4 CN (~14 stalls): ratio = 0.6 * 0.25 = 0.15
                // Claude Opus (~30 stalls): ratio = 0.6 * 0.25 = 0.15 (capped)
                const stallPenalty = Math.min(stallCountRef.current * 0.08, 0.75);
                const adjustedRatio = SPEED_RATIO * (1 - stallPenalty);
                const steadyCps = clamp(effectiveCps * adjustedRatio, MIN_CPS, MAX_CPS);

                // Warmup: linearly blend from MIN_CPS to steady CPS over 5 seconds
                const WARMUP_S = 5;
                const warmup = clamp(elapsedS / WARMUP_S, 0, 1);
                cps = MIN_CPS + (steadyCps - MIN_CPS) * warmup;

                phaseRef.current = 'rendering';
            }

            currentCpsRef.current = cps;
            wasRenderingRef.current = true;
            const chars = Math.max(1, Math.min(Math.round(cps * dt), backlog));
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
            syncImmediate(content);
            return;
        }

        const appended = [...content.slice(prev.length)];
        if (appended.length > LARGE_APPEND) {
            syncImmediate(content);
            return;
        }

        targetRef.current = content;
        targetCharsRef.current = [...targetCharsRef.current, ...appended];
        targetCountRef.current += appended.length;

        const now = performance.now();

        // Track stalls: if gap since last input > 300ms, this is a stall
        if (lastInputTsRef.current > 0 && now - lastInputTsRef.current > 300) {
            stallCountRef.current++;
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

    // When streaming ends, flush
    useEffect(() => {
        if (!streaming && targetCountRef.current > displayedCountRef.current) {
            startLoop();
        }
    }, [streaming, startLoop]);

    useEffect(() => () => stopLoop(), [stopLoop]);

    return { content: displayed, debug: debugInfo };
}
