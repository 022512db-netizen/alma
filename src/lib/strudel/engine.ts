import { reify } from '@strudel/core';
import { mini } from '@strudel/mini';
import { webaudioOutput } from '@strudel/webaudio';
import { initStrudel, evaluate as strudelEvaluate } from '@strudel/web';

// Declare global functions that @strudel/web provides
declare global {
    function getAudioContext(): AudioContext;
    function hush(): void;
}

export interface StrudelEngine {
    audioContext: AudioContext | null;
    analyser: AnalyserNode | null;
    gainNode: GainNode | null;
    isInitialized: boolean;
    cycleTime: number;
    scheduler: { start: () => void; stop: () => void; now: () => number } | null;
}

let engine: StrudelEngine = {
    audioContext: null,
    analyser: null,
    gainNode: null,
    isInitialized: false,
    cycleTime: 0,
    scheduler: null,
};

let initPromise: Promise<void> | null = null;

export async function initStrudelEngine(): Promise<StrudelEngine> {
    if (engine.isInitialized) {
        return engine;
    }

    if (initPromise) {
        await initPromise;
        return engine;
    }

    initPromise = (async () => {
        try {
            // Initialize Strudel with all global functions (stack, note, sound, etc.)
            await initStrudel();

            // Get Strudel's AudioContext (provided by initStrudel)
            const audioContext = getAudioContext();

            // Create our audio chain: gainNode -> analyser -> destination
            const gainNode = audioContext.createGain();
            gainNode.gain.value = 1.0;

            const analyser = audioContext.createAnalyser();
            analyser.fftSize = 256;
            analyser.smoothingTimeConstant = 0.8;

            // Connect: gainNode -> analyser -> destination
            gainNode.connect(analyser);
            analyser.connect(audioContext.destination);

            engine = {
                audioContext,
                analyser,
                gainNode,
                isInitialized: true,
                cycleTime: 0,
                scheduler: null,
            };
        } catch (error) {
            console.error('Failed to initialize Strudel engine:', error);
            throw error;
        }
    })();

    await initPromise;
    return engine;
}

export function getStrudelEngine(): StrudelEngine {
    return engine;
}

export interface Pattern {
    queryArc: (start: number, end: number) => unknown[];
    withCps: (cps: number) => Pattern;
    scheduler: (
        output: unknown,
        lookahead?: number
    ) => {
        start: () => void;
        stop: () => void;
        now: () => number;
    };
}

export interface EvaluationResult {
    pattern: Pattern | null;
    error: Error | null;
}

export async function evaluateCode(code: string): Promise<EvaluationResult> {
    try {
        if (!engine.isInitialized) {
            await initStrudelEngine();
        }

        // Debug: log the input code
        console.log('[Strudel] Evaluating code:', code);

        // Use the evaluate function from @strudel/web
        // It returns a pattern that can be scheduled
        const result = await strudelEvaluate(code);

        // Debug: log the result structure
        console.log('[Strudel] evaluate result:', result);
        console.log('[Strudel] result keys:', result ? Object.keys(result) : 'null');

        // Handle different result structures - @strudel/web might return different formats
        let pattern = result?.pattern;

        // If pattern is not in result.pattern, try result itself
        if (!pattern && result) {
            // Check if result itself is a pattern (has queryArc or withCps method)
            if (typeof result.queryArc === 'function' || typeof result.withCps === 'function') {
                pattern = result;
            }
        }

        // Validate the pattern has the methods we need
        if (!pattern) {
            console.error('[Strudel] No pattern found in result:', result);
            throw new Error('Code did not produce a valid pattern');
        }

        // Check if it's a valid pattern object
        const hasScheduler = typeof pattern.scheduler === 'function';
        const hasWithCps = typeof pattern.withCps === 'function';

        console.log('[Strudel] pattern validation:', { hasScheduler, hasWithCps });

        if (!hasScheduler && !hasWithCps) {
            console.error('[Strudel] Pattern missing required methods:', pattern);
            throw new Error('Code did not produce a valid pattern');
        }

        return { pattern: pattern as Pattern, error: null };
    } catch (error) {
        console.error('[Strudel] Evaluation error:', error);
        return { pattern: null, error: error as Error };
    }
}

export interface PlaybackState {
    isPlaying: boolean;
    cycleTime: number;
    bpm: number;
}

let currentScheduler: { start: () => void; stop: () => void; now: () => number } | null = null;
const playbackState: PlaybackState = {
    isPlaying: false,
    cycleTime: 0,
    bpm: 120,
};

export function getPlaybackState(): PlaybackState {
    return { ...playbackState };
}

export function setBpm(bpm: number): void {
    playbackState.bpm = Math.max(20, Math.min(300, bpm));
}

export async function play(pattern: Pattern): Promise<void> {
    if (!engine.isInitialized) {
        await initStrudelEngine();
    }

    // Stop any existing playback
    stop();

    const audioContext = engine.audioContext;
    if (!audioContext) {
        throw new Error('Audio context not available');
    }

    // Resume audio context if suspended (required for autoplay policy)
    if (audioContext.state === 'suspended') {
        await audioContext.resume();
    }

    // Create output configuration routing through our gainNode -> analyser -> destination
    const output = webaudioOutput({
        audioContext,
        destination: engine.gainNode || audioContext.destination,
    });

    // Start the scheduler
    const cps = playbackState.bpm / 60 / 4; // cycles per second
    currentScheduler = pattern.withCps(cps).scheduler(output, 0.1);

    // Start playback
    currentScheduler.start();

    playbackState.isPlaying = true;
    engine.scheduler = currentScheduler;

    // Update cycle time periodically
    const updateCycleTime = () => {
        if (playbackState.isPlaying && currentScheduler) {
            playbackState.cycleTime = currentScheduler.now();
            requestAnimationFrame(updateCycleTime);
        }
    };
    updateCycleTime();
}

export function stop(): void {
    if (currentScheduler) {
        currentScheduler.stop();
        currentScheduler = null;
    }

    playbackState.isPlaying = false;
    playbackState.cycleTime = 0;
    engine.scheduler = null;
}

export function pause(): void {
    if (currentScheduler) {
        currentScheduler.stop();
    }
    playbackState.isPlaying = false;
}

export function getAnalyser(): AnalyserNode | null {
    return engine.analyser;
}

export function getAudioData(): Uint8Array {
    const analyser = engine.analyser;
    if (!analyser) {
        return new Uint8Array(128);
    }

    const dataArray = new Uint8Array(analyser.frequencyBinCount);
    analyser.getByteFrequencyData(dataArray);
    return dataArray;
}

// Cleanup function
export function cleanup(): void {
    stop();

    if (engine.gainNode) {
        engine.gainNode.disconnect();
    }

    if (engine.analyser) {
        engine.analyser.disconnect();
    }

    // Note: Don't close Strudel's shared AudioContext
    // as it might be used elsewhere

    engine = {
        audioContext: null,
        analyser: null,
        gainNode: null,
        isInitialized: false,
        cycleTime: 0,
        scheduler: null,
    };

    initPromise = null;
}

// Re-export for convenience
export { mini, reify };
