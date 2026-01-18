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
    gainNode: GainNode | null;
    isInitialized: boolean;
    cycleTime: number;
}

let engine: StrudelEngine = {
    audioContext: null,
    analyser: null,
    gainNode: null,
    isInitialized: false,
    cycleTime: 0,
};

let initPromise: Promise<void> | null = null;
let stopPlayback: (() => void) | null = null;
let audioContextPatched = false;

// Strudel module references (loaded dynamically)
// eslint-disable-next-line @typescript-eslint/no-explicit-any
let strudelWeb: any = null;
// eslint-disable-next-line @typescript-eslint/no-explicit-any
let strudelMini: any = null;

// Patch AudioContext to intercept audio output for visualization
function patchAudioContext() {
    if (audioContextPatched) return;
    audioContextPatched = true;

    const OriginalAudioContext = window.AudioContext;

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    (window as any).AudioContext = class PatchedAudioContext extends OriginalAudioContext {
        private _patchedDestination: GainNode | null = null;
        public _almaAnalyser: AnalyserNode | null = null;

        constructor(...args: ConstructorParameters<typeof AudioContext>) {
            super(...args);

            // Create our audio chain: gainNode -> analyser -> real destination
            this._almaAnalyser = this.createAnalyser();
            this._almaAnalyser.fftSize = 256;
            this._almaAnalyser.smoothingTimeConstant = 0.8;

            this._patchedDestination = this.createGain();
            this._patchedDestination.connect(this._almaAnalyser);
            this._almaAnalyser.connect(super.destination);

            console.log('[Strudel] AudioContext created with analyser chain');
        }

        get destination(): AudioDestinationNode {
            return this._patchedDestination as unknown as AudioDestinationNode;
        }

        get realDestination(): AudioDestinationNode {
            return super.destination;
        }
    };

    console.log('[Strudel] AudioContext patched');
}

// Load Strudel modules dynamically AFTER patching AudioContext
async function loadStrudelModules() {
    if (strudelWeb) return;

    // Patch BEFORE loading Strudel
    patchAudioContext();

    // Dynamic imports - these will use the patched AudioContext
    strudelWeb = await import('@strudel/web');
    strudelMini = await import('@strudel/mini');

    console.log('[Strudel] Modules loaded');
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
            // Load Strudel modules (patches AudioContext first)
            await loadStrudelModules();

            // Initialize Strudel with all global functions (stack, note, sound, etc.)
            await strudelWeb.initStrudel();

            // Get Strudel's AudioContext (now patched)
            const audioContext = getAudioContext();

            // Get the analyser from our patched AudioContext
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const analyser = (audioContext as any)._almaAnalyser as AnalyserNode;
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const gainNode = (audioContext as any)._patchedDestination as GainNode;

            engine = {
                audioContext,
                analyser,
                gainNode,
                isInitialized: true,
                cycleTime: 0,
            };

            console.log('[Strudel] Engine initialized with patched AudioContext');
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

        // Use the evaluate function from dynamically loaded @strudel/web
        const evalResult = await strudelWeb.evaluate(code);

        console.log('[Strudel] evaluate result:', evalResult);

        // Handle both { pattern } and direct pattern return formats
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const result: any = (evalResult as any)?.pattern || evalResult;

        // Check if result is a valid Strudel pattern
        if (!result || (!result._Pattern && typeof result.query !== 'function')) {
            console.error('[Strudel] No valid pattern in result:', result);
            throw new Error('Code did not produce a valid pattern');
        }

        // The pattern from @strudel/web should have a .play() method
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
    // play() returns a stop function
    if (typeof pattern.play === 'function') {
        const result = pattern.play();
        // Store the stop function if returned
        if (typeof result === 'function') {
            stopPlayback = result;
        }
        playbackState.isPlaying = true;
        console.log('[Strudel] Playing with pattern.play(), stop function:', typeof result);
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

    // Use the hush function from dynamically loaded @strudel/web
    try {
        if (strudelWeb?.hush) {
            strudelWeb.hush();
            console.log('[Strudel] Called strudelWeb.hush()');
        }
    } catch (e) {
        console.warn('[Strudel] strudelWeb.hush() error:', e);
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

    if (engine.gainNode) {
        engine.gainNode.disconnect();
    }

    if (engine.analyser) {
        engine.analyser.disconnect();
    }

    engine = {
        audioContext: null,
        analyser: null,
        gainNode: null,
        isInitialized: false,
        cycleTime: 0,
    };

    initPromise = null;
}

// Re-export mini function (requires modules to be loaded first)
export function getMini() {
    return strudelMini?.mini;
}
