import { useCallback, useEffect, useRef, useState } from 'react';
import {
    initStrudelEngine,
    evaluateCode,
    play,
    stop as stopEngine,
    getPlaybackState,
    getAudioDataSync,
    getActiveLocationIds,
    setBpm as setEngineBpm,
    type Pattern,
    type MiniLocation,
} from '@/lib/strudel';

export interface UseLiveCodingOptions {
    initialCode?: string;
    autoPlay?: boolean;
    bpm?: number;
}

export interface UseLiveCodingReturn {
    // State
    isPlaying: boolean;
    isReady: boolean;
    isLoading: boolean;
    error: Error | null;
    code: string;
    bpm: number;
    cycleTime: number;
    audioData: Float32Array;
    miniLocations: MiniLocation[];
    activeLocationIds: Set<string>;

    // Operations
    setCode: (code: string) => void;
    evaluate: () => Promise<void>;
    play: () => Promise<void>;
    stop: () => void;
    toggle: () => Promise<void>;
    setBpm: (bpm: number) => void;

    // Utilities
    updateAudioData: () => void;
}

export function useLiveCoding(options: UseLiveCodingOptions = {}): UseLiveCodingReturn {
    const { initialCode = '', autoPlay = false, bpm: initialBpm = 120 } = options;

    const [isReady, setIsReady] = useState(false);
    const [isLoading, setIsLoading] = useState(false);
    const [isPlaying, setIsPlaying] = useState(false);
    const [error, setError] = useState<Error | null>(null);
    const [code, setCode] = useState(initialCode);
    const [bpm, setBpmState] = useState(initialBpm);
    const [cycleTime, setCycleTime] = useState(0);
    const [audioData, setAudioData] = useState<Float32Array>(new Float32Array(512));
    const [miniLocations, setMiniLocations] = useState<MiniLocation[]>([]);
    const [activeLocationIds, setActiveLocationIds] = useState<Set<string>>(new Set());

    const patternRef = useRef<Pattern | null>(null);
    const animationFrameRef = useRef<number | null>(null);
    const isInitializingRef = useRef(false);

    // Engine init is LAZY (first play/evaluate), not on mount. Initializing on
    // mount meant that merely scrolling a message with a strudel code block into
    // view loaded and evaluated the whole @strudel/web bundle (superdough,
    // samples, audio context) synchronously on the main thread — a ~0.9 s stall
    // in the middle of scrolling a thread the user never intended to play.
    const ensureEngine = useCallback(async () => {
        if (isReady) return;
        if (isInitializingRef.current) return;
        isInitializingRef.current = true;
        try {
            setIsLoading(true);
            await initStrudelEngine();
            setIsReady(true);
            setError(null);
        } catch (err) {
            setError(err as Error);
            console.error('Failed to initialize Strudel engine:', err);
            throw err;
        } finally {
            setIsLoading(false);
            isInitializingRef.current = false;
        }
    }, [isReady]);

    useEffect(() => {
        return () => {
            // Cleanup on unmount
            if (animationFrameRef.current) {
                cancelAnimationFrame(animationFrameRef.current);
            }
            // Note: stopEngine is async but we can't await in cleanup
            stopEngine().catch(console.error);
        };
    }, []);

    // Update cycle time, audio data, and active locations when playing
    useEffect(() => {
        if (!isPlaying) {
            if (animationFrameRef.current) {
                cancelAnimationFrame(animationFrameRef.current);
                animationFrameRef.current = null;
            }
            // Clear active highlights when stopped
            setActiveLocationIds(new Set());
            return;
        }

        const updateLoop = () => {
            const state = getPlaybackState();
            setCycleTime(state.cycleTime);
            setAudioData(getAudioDataSync());
            // Update active location IDs for highlighting
            setActiveLocationIds(getActiveLocationIds());
            animationFrameRef.current = requestAnimationFrame(updateLoop);
        };

        animationFrameRef.current = requestAnimationFrame(updateLoop);

        return () => {
            if (animationFrameRef.current) {
                cancelAnimationFrame(animationFrameRef.current);
                animationFrameRef.current = null;
            }
        };
    }, [isPlaying]);

    // Auto-play on initial code if enabled
    useEffect(() => {
        if (autoPlay && initialCode) {
            evaluateAndPlay(initialCode);
        }
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [autoPlay]);

    const evaluateCode_ = useCallback(async () => {
        try {
            await ensureEngine();
        } catch {
            return;
        }

        setIsLoading(true);
        setError(null);

        try {
            const result = await evaluateCode(code);

            if (result.error) {
                setError(result.error);
                return;
            }

            patternRef.current = result.pattern;
            // Store mini locations for highlighting
            setMiniLocations(result.miniLocations);

            // If already playing, update the pattern
            if (isPlaying && result.pattern) {
                await play(result.pattern);
            }
        } catch (err) {
            setError(err as Error);
        } finally {
            setIsLoading(false);
        }
    }, [code, ensureEngine, isPlaying]);

    const evaluateAndPlay = useCallback(
        async (codeToPlay?: string) => {
            try {
                await ensureEngine();
            } catch {
                return;
            }

            const targetCode = codeToPlay ?? code;
            setIsLoading(true);
            setError(null);

            try {
                const result = await evaluateCode(targetCode);

                if (result.error) {
                    setError(result.error);
                    return;
                }

                patternRef.current = result.pattern;
                // Store mini locations for highlighting
                setMiniLocations(result.miniLocations);

                if (result.pattern) {
                    await play(result.pattern);
                    setIsPlaying(true);
                }
            } catch (err) {
                setError(err as Error);
            } finally {
                setIsLoading(false);
            }
        },
        [code, ensureEngine]
    );

    const playPattern = useCallback(async () => {
        try {
            await ensureEngine();
        } catch {
            return;
        }

        // If no pattern exists, evaluate first
        if (!patternRef.current) {
            await evaluateAndPlay();
            return;
        }

        try {
            await play(patternRef.current);
            setIsPlaying(true);
            setError(null);
        } catch (err) {
            setError(err as Error);
        }
    }, [ensureEngine, evaluateAndPlay]);

    const stopPattern = useCallback(async () => {
        await stopEngine();
        setIsPlaying(false);
        setCycleTime(0);
    }, []);

    const togglePlayback = useCallback(async () => {
        if (isPlaying) {
            await stopPattern();
        } else {
            await playPattern();
        }
    }, [isPlaying, playPattern, stopPattern]);

    const setBpm = useCallback((newBpm: number) => {
        setEngineBpm(newBpm);
        setBpmState(newBpm);
    }, []);

    const updateAudioData = useCallback(() => {
        setAudioData(getAudioDataSync());
    }, []);

    const setCodeCallback = useCallback((newCode: string) => {
        setCode(newCode);
        setError(null);
    }, []);

    return {
        // State
        isPlaying,
        isReady,
        isLoading,
        error,
        code,
        bpm,
        cycleTime,
        audioData,
        miniLocations,
        activeLocationIds,

        // Operations
        setCode: setCodeCallback,
        evaluate: evaluateCode_,
        play: playPattern,
        stop: stopPattern,
        toggle: togglePlayback,
        setBpm,

        // Utilities
        updateAudioData,
    };
}

// Manager for global live coding state (for StrudelBlock cards)
let activeInstanceId: string | null = null;
const instanceCallbacks = new Map<string, () => void>();

export function registerLiveCodingInstance(id: string, onStop: () => void): void {
    instanceCallbacks.set(id, onStop);
}

export function unregisterLiveCodingInstance(id: string): void {
    instanceCallbacks.delete(id);
    if (activeInstanceId === id) {
        activeInstanceId = null;
    }
}

export function setActiveLiveCodingInstance(id: string): void {
    // Stop any existing active instance
    if (activeInstanceId && activeInstanceId !== id) {
        const callback = instanceCallbacks.get(activeInstanceId);
        if (callback) {
            callback();
        }
    }
    activeInstanceId = id;
}

export function getActiveLiveCodingInstance(): string | null {
    return activeInstanceId;
}
