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

// Hap (event) with location context for highlighting
export interface HapLocation {
    start: number;
    end: number;
}

export interface Hap {
    whole?: { begin: { valueOf: () => number }; end: { valueOf: () => number } };
    part?: { begin: { valueOf: () => number }; end: { valueOf: () => number } };
    value?: { color?: string };
    context?: {
        locations?: HapLocation[];
    };
    hasOnset?: () => boolean;
    isActive?: (time: number) => boolean;
}

// Mini location from transpiler [start, end]
export type MiniLocation = [number, number];

// Strudel REPL interface
interface StrudelRepl {
    scheduler: {
        now: () => number;
        pattern?: {
            queryArc: (begin: number, end: number, options?: unknown) => Hap[];
        };
    };
    state: {
        miniLocations: MiniLocation[];
    };
    evaluate: (code: string, autoplay?: boolean) => Promise<unknown>;
    stop: () => void;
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

// Store the repl object for highlight access
let strudelRepl: StrudelRepl | null = null;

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
            // initStrudel returns the repl object which we need for highlight access
            const repl = await initStrudel();
            strudelRepl = repl as unknown as StrudelRepl;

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

            console.log('[Strudel] Engine initialized with repl:', !!strudelRepl);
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
    miniLocations: MiniLocation[];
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

        // Get mini locations from repl state (updated by evaluate)
        const miniLocations = strudelRepl?.state?.miniLocations || [];
        console.log('[Strudel] miniLocations:', miniLocations.length, miniLocations);

        return { pattern: patternWithAnalyzer as Pattern, error: null, miniLocations };
    } catch (error) {
        console.error('[Strudel] Evaluation error:', error);
        return { pattern: null, error: error as Error, miniLocations: [] };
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

    // Resume the audio context whenever it is not running. 'suspended' is the
    // autoplay-policy state, but Chromium also parks contexts as 'interrupted'
    // (not in the TS lib's union) when the window was hidden/occluded at
    // creation or got occluded later — on Windows the Live Coding window is
    // created with show:false, so its context could start life interrupted and
    // a suspended-only check never resumed it: the scheduler ran ("Playing…",
    // loop advancing) but audio rendering was dead (user diagnosis, Win11).
    // resume() recovers from 'interrupted' exactly like from 'suspended'.
    if (audioContext.state !== 'running') {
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
    // Nothing was ever started: don't pull the whole @strudel/web bundle in
    // just to hush silence. (This runs from every StrudelBlock unmount — i.e.
    // every time the virtual list scrolls a code block out of view.)
    if (!engine.isInitialized && !initPromise) {
        playbackState.isPlaying = false;
        playbackState.cycleTime = 0;
        return;
    }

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
    strudelRepl = null;
    initPromise = null;
}

// ============================================
// Code Highlighting API
// ============================================

// Get mini locations from the last evaluation (for highlighting setup)
export function getMiniLocations(): MiniLocation[] {
    if (!strudelRepl) return [];
    return strudelRepl.state.miniLocations || [];
}

// Get the current cycle time from the scheduler
export function getCurrentCycleTime(): number {
    if (!strudelRepl?.scheduler) return 0;
    try {
        return strudelRepl.scheduler.now();
    } catch {
        return 0;
    }
}

// Query active haps at the current time
export function getActiveHaps(lookbehind = 0.1, lookahead = 0.05): Hap[] {
    if (!strudelRepl?.scheduler?.pattern) return [];

    try {
        const now = strudelRepl.scheduler.now();
        const begin = now - lookbehind;
        const end = now + lookahead;

        const haps = strudelRepl.scheduler.pattern.queryArc(begin, end);

        // Filter to only haps that are currently active
        return haps.filter(hap => {
            if (typeof hap.isActive === 'function') {
                return hap.isActive(now);
            }
            // Fallback: check if current time is within the hap's whole span
            if (hap.whole) {
                const hapBegin = hap.whole.begin.valueOf();
                const hapEnd = hap.whole.end.valueOf();
                return now >= hapBegin && now < hapEnd;
            }
            return false;
        });
    } catch (e) {
        console.warn('[Strudel] getActiveHaps error:', e);
        return [];
    }
}

// Get active location IDs (for efficient matching)
export function getActiveLocationIds(): Set<string> {
    const activeHaps = getActiveHaps();
    const ids = new Set<string>();

    for (const hap of activeHaps) {
        if (!hap.context?.locations) continue;
        for (const loc of hap.context.locations) {
            ids.add(`${loc.start}:${loc.end}`);
        }
    }

    return ids;
}
