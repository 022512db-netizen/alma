import { mini } from '@strudel/mini';
import { initStrudel, evaluate as strudelEvaluate, hush as strudelHush } from '@strudel/web';

// Declare global functions that @strudel/web provides
declare global {
    function getAudioContext(): AudioContext;
}

// Extended pattern interface with play method from @strudel/web
export interface Pattern {
    _Pattern?: boolean;
    query?: (state: unknown) => unknown[];
    play: () => void;
}

export interface StrudelEngine {
    audioContext: AudioContext | null;
    analyser: AnalyserNode | null;
    isInitialized: boolean;
    cycleTime: number;
}

let engine: StrudelEngine = {
    audioContext: null,
    analyser: null,
    isInitialized: false,
    cycleTime: 0,
};

let initPromise: Promise<void> | null = null;
let stopPlayback: (() => void) | null = null;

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

            // Get Strudel's AudioContext
            const audioContext = getAudioContext();

            // Create analyser for visualization
            // Note: This analyser won't receive Strudel's audio directly
            // We'll need to use a different approach for visualization
            const analyser = audioContext.createAnalyser();
            analyser.fftSize = 256;
            analyser.smoothingTimeConstant = 0.8;

            engine = {
                audioContext,
                analyser,
                isInitialized: true,
                cycleTime: 0,
            };

            console.log('[Strudel] Engine initialized');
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

export interface EvaluationResult {
    pattern: Pattern | null;
    error: Error | null;
}

export async function evaluateCode(code: string): Promise<EvaluationResult> {
    try {
        if (!engine.isInitialized) {
            await initStrudelEngine();
        }

        console.log('[Strudel] Evaluating code:', code);

        // Use the evaluate function from @strudel/web
        const evalResult = await strudelEvaluate(code);

        console.log('[Strudel] evaluate result:', evalResult);

        // Handle both { pattern } and direct pattern return formats
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const result: any = (evalResult as any)?.pattern || evalResult;

        // Check if result is a valid Strudel pattern
        if (!result || (!result._Pattern && typeof result.query !== 'function')) {
            console.error('[Strudel] No valid pattern in result:', result);
            throw new Error('Code did not produce a valid pattern');
        }

        console.log('[Strudel] pattern has play:', typeof result.play === 'function');

        return { pattern: result as Pattern, error: null };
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

    // Use the pattern's built-in .play() method from @strudel/web
    if (typeof pattern.play === 'function') {
        const result = pattern.play();
        if (typeof result === 'function') {
            stopPlayback = result;
        }
        playbackState.isPlaying = true;
        console.log('[Strudel] Playing with pattern.play()');
    } else {
        throw new Error('Pattern does not have a play method');
    }
}

export function stop(): void {
    // First try the stored stop function from play()
    if (stopPlayback) {
        try {
            stopPlayback();
            console.log('[Strudel] Stopped with stopPlayback()');
        } catch (e) {
            console.warn('[Strudel] stopPlayback() error:', e);
        }
        stopPlayback = null;
    }

    // Use hush from @strudel/web
    try {
        strudelHush();
        console.log('[Strudel] Called hush()');
    } catch (e) {
        console.warn('[Strudel] hush() error:', e);
    }

    playbackState.isPlaying = false;
    playbackState.cycleTime = 0;
}

export function pause(): void {
    stop();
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

    if (engine.analyser) {
        engine.analyser.disconnect();
    }

    engine = {
        audioContext: null,
        analyser: null,
        isInitialized: false,
        cycleTime: 0,
    };

    initPromise = null;
}

// Re-export for convenience
export { mini };
