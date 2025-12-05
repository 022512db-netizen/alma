import { createContext, useContext, useState, useCallback, ReactNode, useEffect, useRef } from 'react';

// Slow timing for after onboarding (more dramatic reveal)
const SLOW_INITIAL_DELAY = 0;
const SLOW_SIDEBAR_DELAY = 200;
const SLOW_BUTTONS_DELAY = 200;
const SLOW_CONTENT_DELAY = 200;
const SLOW_MESSAGES_DELAY = 200;
const SLOW_INPUT_DELAY = 200;
const SLOW_FADE_DURATION = 1000;

// Fast timing for normal app startup (quick and snappy)
const FAST_INITIAL_DELAY = 0;
const FAST_SIDEBAR_DELAY = 50;
const FAST_BUTTONS_DELAY = 50;
const FAST_CONTENT_DELAY = 50;
const FAST_MESSAGES_DELAY = 50;
const FAST_INPUT_DELAY = 50;
const FAST_FADE_DURATION = 300;

interface RevealState {
    sidebarVisible: boolean;
    buttonsVisible: boolean;
    contentVisible: boolean;
    messagesVisible: boolean;
    inputVisible: boolean;
    isRevealing: boolean;
    fadeDuration: number;
    immediate: boolean; // When true, transitions should be instant (0ms)
}

interface RevealContextValue extends RevealState {
    startReveal: (fast?: boolean) => void;
    skipReveal: () => void;
    hideAllImmediately: () => void;
}

const RevealContext = createContext<RevealContextValue | null>(null);

interface RevealProviderProps {
    children: ReactNode;
    initialRevealed?: boolean;
}

export function RevealProvider({ children, initialRevealed = true }: RevealProviderProps) {
    // Track whether we should use fast timing (for normal startup without onboarding)
    const useFastTimingRef = useRef(initialRevealed);

    // Always start with elements hidden for the fade-in animation
    const [state, setState] = useState<RevealState>(() => ({
        sidebarVisible: false,
        buttonsVisible: false,
        contentVisible: false,
        messagesVisible: false,
        inputVisible: false,
        isRevealing: initialRevealed, // Start revealing immediately if already past onboarding
        fadeDuration: initialRevealed ? FAST_FADE_DURATION : SLOW_FADE_DURATION,
        immediate: false,
    }));

    const startReveal = useCallback((fast?: boolean) => {
        // If fast is explicitly passed, use it; otherwise use slow timing (for onboarding)
        const useFast = fast ?? false;
        useFastTimingRef.current = useFast;

        // First, immediately hide all elements (no transition)
        setState(prev => ({
            ...prev,
            sidebarVisible: false,
            buttonsVisible: false,
            contentVisible: false,
            messagesVisible: false,
            inputVisible: false,
            isRevealing: true,
            fadeDuration: useFast ? FAST_FADE_DURATION : SLOW_FADE_DURATION,
            immediate: true,
        }));

        // After a frame, enable transitions for the reveal animation
        window.requestAnimationFrame(() => {
            window.requestAnimationFrame(() => {
                setState(prev => ({
                    ...prev,
                    immediate: false,
                }));
            });
        });
    }, []);

    const skipReveal = useCallback(() => {
        setState({
            sidebarVisible: true,
            buttonsVisible: true,
            contentVisible: true,
            messagesVisible: true,
            inputVisible: true,
            isRevealing: false,
            fadeDuration: FAST_FADE_DURATION,
            immediate: false,
        });
    }, []);

    const hideAllImmediately = useCallback(() => {
        setState({
            sidebarVisible: false,
            buttonsVisible: false,
            contentVisible: false,
            messagesVisible: false,
            inputVisible: false,
            isRevealing: false,
            fadeDuration: SLOW_FADE_DURATION,
            immediate: true,
        });
    }, []);

    useEffect(() => {
        if (!state.isRevealing) {
            return;
        }

        const useFast = useFastTimingRef.current;

        // Select timing based on mode
        const INITIAL_DELAY = useFast ? FAST_INITIAL_DELAY : SLOW_INITIAL_DELAY;
        const SIDEBAR_DELAY = useFast ? FAST_SIDEBAR_DELAY : SLOW_SIDEBAR_DELAY;
        const BUTTONS_DELAY = useFast ? FAST_BUTTONS_DELAY : SLOW_BUTTONS_DELAY;
        const CONTENT_DELAY = useFast ? FAST_CONTENT_DELAY : SLOW_CONTENT_DELAY;
        const MESSAGES_DELAY = useFast ? FAST_MESSAGES_DELAY : SLOW_MESSAGES_DELAY;
        const INPUT_DELAY = useFast ? FAST_INPUT_DELAY : SLOW_INPUT_DELAY;
        const FADE_DURATION = useFast ? FAST_FADE_DURATION : SLOW_FADE_DURATION;

        // Step 1: Show sidebar (after initial delay)
        const sidebarTimer = window.setTimeout(() => {
            setState(prev => ({ ...prev, sidebarVisible: true }));
        }, INITIAL_DELAY + SIDEBAR_DELAY);

        // Step 2: Show buttons
        const buttonsTimer = window.setTimeout(
            () => {
                setState(prev => ({ ...prev, buttonsVisible: true }));
            },
            INITIAL_DELAY + SIDEBAR_DELAY + FADE_DURATION + BUTTONS_DELAY
        );

        // Step 3: Show content (for non-thread pages)
        const contentTimer = window.setTimeout(
            () => {
                setState(prev => ({ ...prev, contentVisible: true }));
            },
            INITIAL_DELAY + SIDEBAR_DELAY + FADE_DURATION + BUTTONS_DELAY + FADE_DURATION + CONTENT_DELAY
        );

        // Step 4: Show messages (for thread pages)
        const messagesTimer = window.setTimeout(
            () => {
                setState(prev => ({ ...prev, messagesVisible: true }));
            },
            INITIAL_DELAY + SIDEBAR_DELAY + FADE_DURATION + BUTTONS_DELAY + FADE_DURATION + MESSAGES_DELAY
        );

        // Step 5: Show input (for thread pages, after messages)
        const inputTimer = window.setTimeout(
            () => {
                setState(prev => ({ ...prev, inputVisible: true }));
            },
            INITIAL_DELAY + SIDEBAR_DELAY + FADE_DURATION + BUTTONS_DELAY + FADE_DURATION + MESSAGES_DELAY + FADE_DURATION + INPUT_DELAY
        );

        // Step 6: Mark reveal complete
        const completeTimer = window.setTimeout(
            () => {
                setState(prev => ({ ...prev, isRevealing: false }));
            },
            INITIAL_DELAY + SIDEBAR_DELAY + FADE_DURATION + BUTTONS_DELAY + FADE_DURATION + MESSAGES_DELAY + FADE_DURATION + INPUT_DELAY + FADE_DURATION
        );

        return () => {
            window.clearTimeout(sidebarTimer);
            window.clearTimeout(buttonsTimer);
            window.clearTimeout(contentTimer);
            window.clearTimeout(messagesTimer);
            window.clearTimeout(inputTimer);
            window.clearTimeout(completeTimer);
        };
    }, [state.isRevealing]);

    return <RevealContext.Provider value={{ ...state, startReveal, skipReveal, hideAllImmediately }}>{children}</RevealContext.Provider>;
}

export function useReveal() {
    const context = useContext(RevealContext);
    if (!context) {
        throw new Error('useReveal must be used within a RevealProvider');
    }
    return context;
}
