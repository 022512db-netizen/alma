import { reify } from '@strudel/core';
import { mini } from '@strudel/mini';
import { webaudioOutput } from '@strudel/webaudio';
import { initStrudel, evaluate as strudelEvaluate } from '@strudel/web';

export interface StrudelEngine {
    audioContext: AudioContext | null;
    analyser: AnalyserNode | null;
    isInitialized: boolean;
    cycleTime: number;
    scheduler: { start: () => void; stop: () => void; now: () => number } | null;
}

let engine: StrudelEngine = {
    audioContext: null,
    analyser: null,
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

            // Create audio context
            const audioContext = new AudioContext();

            // Create analyser node for visualization
            const analyser = audioContext.createAnalyser();
            analyser.fftSize = 256;
            analyser.smoothingTimeConstant = 0.8;

            // Connect analyser to destination
            analyser.connect(audioContext.destination);

            engine = {
                audioContext,
                analyser,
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

        // Use the evaluate function from @strudel/web
        // It returns a pattern that can be scheduled
        const { pattern } = await strudelEvaluate(code);

        if (!pattern) {
            throw new Error('Code did not produce a valid pattern');
        }

        return { pattern: pattern as Pattern, error: null };
    } catch (error) {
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

    // Create output configuration with analyser
    const output = webaudioOutput({
        audioContext,
        destination: engine.analyser || audioContext.destination,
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

    if (engine.audioContext && engine.audioContext.state !== 'closed') {
        engine.audioContext.close();
    }

    engine = {
        audioContext: null,
        analyser: null,
        isInitialized: false,
        cycleTime: 0,
        scheduler: null,
    };

    initPromise = null;
}

// Re-export for convenience
export { mini, reify };
