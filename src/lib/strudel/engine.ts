// Declare global functions that @strudel/web provides
declare global {
    function getAudioContext(): AudioContext;
}

// Extended pattern interface with play method from @strudel/web
export interface Pattern {
    _Pattern?: boolean;
    query?: (state: unknown) => unknown[];
    play: () => void;
    analyze: (id: number) => Pattern;
}

export interface StrudelEngine {
    audioContext: AudioContext | null;
    isInitialized: boolean;
    cycleTime: number;
}

let engine: StrudelEngine = {
    audioContext: null,
    isInitialized: false,
    cycleTime: 0,
};

let initPromise: Promise<void> | null = null;
let stopPlayback: (() => void) | null = null;

// Analyser ID for our visualization
const ANALYSER_ID = 1;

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
            // Dynamically import Strudel - only from @strudel/web to avoid duplicate loading
            const { initStrudel } = await import('@strudel/web');

            // Initialize Strudel with all global functions (stack, note, sound, etc.)
            await initStrudel();

            // Get Strudel's AudioContext
            const audioContext = getAudioContext();

            engine = {
                audioContext,
                isInitialized: true,
                cycleTime: 0,
            };

            // Initialize the cached audio data getter for visualization
            // @strudel/web re-exports from @strudel/webaudio which exports from superdough
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const strudelWeb = (await import('@strudel/web')) as any;
            if (typeof strudelWeb.getAnalyzerData === 'function') {
                cachedGetAnalyzerData = strudelWeb.getAnalyzerData;
            }

            console.log('[Strudel] Engine initialized');
        } catch (error) {
            console.error('Failed to initialize Strudel engine:', error);
            throw error;
        }
    })();

    await initPromise;
    return engine;
}

// Dynamic imports storage
let strudelWeb: typeof import('@strudel/web') | null = null;

async function getStrudelWeb() {
    if (!strudelWeb) {
        strudelWeb = await import('@strudel/web');
    }
    return strudelWeb;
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
        const { evaluate: strudelEvaluate } = await getStrudelWeb();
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
        console.log('[Strudel] pattern has analyze:', typeof result.analyze === 'function');

        // Add analyzer for visualization - this routes audio to an analyser node
        // that we can read from using getAnalyzerData
        let patternWithAnalyzer = result;
        if (typeof result.analyze === 'function') {
            patternWithAnalyzer = result.analyze(ANALYSER_ID);
            console.log('[Strudel] Added analyzer with ID:', ANALYSER_ID);
        }

        return { pattern: patternWithAnalyzer as Pattern, error: null };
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
    await stop();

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

export async function stop(): Promise<void> {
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
        const { hush: strudelHush } = await getStrudelWeb();
        strudelHush();
        console.log('[Strudel] Called hush()');
    } catch (e) {
        console.warn('[Strudel] hush() error:', e);
    }

    playbackState.isPlaying = false;
    playbackState.cycleTime = 0;
}

export async function pause(): Promise<void> {
    await stop();
}

// Get audio frequency data for visualization using Strudel's native analyzer
// Returns Float32Array with frequency data in dB (typically -100 to 0)
export async function getAudioData(): Promise<Float32Array> {
    try {
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const strudelWeb = (await getStrudelWeb()) as any;
        if (typeof strudelWeb.getAnalyzerData === 'function') {
            const data = strudelWeb.getAnalyzerData('frequency', ANALYSER_ID);
            if (data && data.length > 0) {
                return data;
            }
        }
    } catch (e) {
        console.warn('[Strudel] getAudioData error:', e);
    }
    // Return empty array if no data available
    return new Float32Array(512);
}

// Synchronous version for use in animation frames - uses cached module
let cachedGetAnalyzerData: ((type: string, id: number) => Float32Array) | null = null;

export function getAudioDataSync(): Float32Array {
    if (cachedGetAnalyzerData) {
        try {
            const data = cachedGetAnalyzerData('frequency', ANALYSER_ID);
            if (data && data.length > 0) {
                return data;
            }
        } catch (e) {
            // Ignore errors in sync version
        }
    }
    return new Float32Array(512);
}

// Initialize the cached analyzer data getter
export async function initAudioDataGetter(): Promise<void> {
    try {
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const strudelWeb = (await getStrudelWeb()) as any;
        if (typeof strudelWeb.getAnalyzerData === 'function') {
            cachedGetAnalyzerData = strudelWeb.getAnalyzerData;
            console.log('[Strudel] Audio data getter initialized');
        }
    } catch (e) {
        console.warn('[Strudel] Failed to init audio data getter:', e);
    }
}

// Cleanup function
export async function cleanup(): Promise<void> {
    await stop();

    engine = {
        audioContext: null,
        isInitialized: false,
        cycleTime: 0,
    };

    cachedGetAnalyzerData = null;
    initPromise = null;
}
