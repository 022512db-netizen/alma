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

// Global analyser that will be connected when AudioContext is created
let globalAnalyser: AnalyserNode | null = null;
let isAudioContextPatched = false;

// Store intercept nodes per context
const interceptNodes = new WeakMap<AudioContext, GainNode>();
const contextAnalysers = new WeakMap<AudioContext, AnalyserNode>();

// Patch AudioContext.prototype BEFORE any AudioContext is created
function patchAudioContextPrototype(): void {
    if (isAudioContextPatched) return;
    isAudioContextPatched = true;

    const originalDestinationGetter = Object.getOwnPropertyDescriptor(AudioContext.prototype, 'destination')?.get;

    if (!originalDestinationGetter) {
        console.warn('[Strudel] Could not patch AudioContext.prototype.destination');
        return;
    }

    Object.defineProperty(AudioContext.prototype, 'destination', {
        get: function (this: AudioContext) {
            const realDest = originalDestinationGetter.call(this);

            // Check if we already have an intercept node for this context
            if (interceptNodes.has(this)) {
                return interceptNodes.get(this)!;
            }

            // Create analyser for this context on first access
            const analyser = this.createAnalyser();
            analyser.fftSize = 256;
            analyser.smoothingTimeConstant = 0.8;
            contextAnalysers.set(this, analyser);

            // Create intercept chain: interceptNode -> analyser -> realDestination
            const interceptNode = this.createGain();
            interceptNode.connect(analyser);
            analyser.connect(realDest);
            interceptNodes.set(this, interceptNode);

            // Store globally for getAudioData
            globalAnalyser = analyser;

            console.log('[Strudel] AudioContext destination intercepted for visualization');
            return interceptNode;
        },
        configurable: true,
    });

    console.log('[Strudel] AudioContext.prototype patched');
}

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
            // Patch AudioContext.prototype BEFORE importing Strudel
            // This ensures any AudioContext created by Strudel will be intercepted
            patchAudioContextPrototype();

            // Dynamically import Strudel - only from @strudel/web to avoid duplicate loading
            const { initStrudel } = await import('@strudel/web');

            // Initialize Strudel with all global functions (stack, note, sound, etc.)
            await initStrudel();

            // Get Strudel's AudioContext
            const audioContext = getAudioContext();

            // Get the analyser that was created during the destination patch
            // or create one if destination wasn't accessed yet
            let analyser = contextAnalysers.get(audioContext);
            if (!analyser) {
                analyser = audioContext.createAnalyser();
                analyser.fftSize = 256;
                analyser.smoothingTimeConstant = 0.8;
                globalAnalyser = analyser;
            }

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

export function getAnalyser(): AnalyserNode | null {
    return engine.analyser;
}

export function getAudioData(): Uint8Array {
    const analyser = engine.analyser || globalAnalyser;
    if (!analyser) {
        return new Uint8Array(128);
    }

    const dataArray = new Uint8Array(analyser.frequencyBinCount);
    analyser.getByteFrequencyData(dataArray);
    return dataArray;
}

// Cleanup function
export async function cleanup(): Promise<void> {
    await stop();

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
