import { createContext, useContext, useState, useCallback, ReactNode, useEffect } from 'react';

const INITIAL_DELAY = 800; // Wait after onboarding fades out before showing elements
const SIDEBAR_DELAY = 500;
const BUTTONS_DELAY = 300;
const CONTENT_DELAY = 300;
const FADE_DURATION = 1200;

interface RevealState {
    sidebarVisible: boolean;
    buttonsVisible: boolean;
    contentVisible: boolean;
    isRevealing: boolean;
    fadeDuration: number;
    immediate: boolean; // When true, transitions should be instant (0ms)
}

interface RevealContextValue extends RevealState {
    startReveal: () => void;
    skipReveal: () => void;
}

const RevealContext = createContext<RevealContextValue | null>(null);

interface RevealProviderProps {
    children: ReactNode;
    initialRevealed?: boolean;
}

export function RevealProvider({ children, initialRevealed = true }: RevealProviderProps) {
    const [state, setState] = useState<RevealState>(() => ({
        sidebarVisible: initialRevealed,
        buttonsVisible: initialRevealed,
        contentVisible: initialRevealed,
        isRevealing: false,
        fadeDuration: FADE_DURATION,
        immediate: !initialRevealed, // Start with immediate=true if not revealed yet
    }));

    const startReveal = useCallback(() => {
        // First, immediately hide all elements (no transition)
        setState(prev => ({
            ...prev,
            sidebarVisible: false,
            buttonsVisible: false,
            contentVisible: false,
            isRevealing: true,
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
            isRevealing: false,
            fadeDuration: FADE_DURATION,
            immediate: false,
        });
    }, []);

    useEffect(() => {
        if (!state.isRevealing) {
            return;
        }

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

        // Step 3: Show content
        const contentTimer = window.setTimeout(
            () => {
                setState(prev => ({ ...prev, contentVisible: true }));
            },
            INITIAL_DELAY + SIDEBAR_DELAY + FADE_DURATION + BUTTONS_DELAY + FADE_DURATION + CONTENT_DELAY
        );

        // Step 4: Mark reveal complete
        const completeTimer = window.setTimeout(
            () => {
                setState(prev => ({ ...prev, isRevealing: false }));
            },
            INITIAL_DELAY + SIDEBAR_DELAY + FADE_DURATION + BUTTONS_DELAY + FADE_DURATION + CONTENT_DELAY + FADE_DURATION
        );

        return () => {
            window.clearTimeout(sidebarTimer);
            window.clearTimeout(buttonsTimer);
            window.clearTimeout(contentTimer);
            window.clearTimeout(completeTimer);
        };
    }, [state.isRevealing]);

    return <RevealContext.Provider value={{ ...state, startReveal, skipReveal }}>{children}</RevealContext.Provider>;
}

export function useReveal() {
    const context = useContext(RevealContext);
    if (!context) {
        throw new Error('useReveal must be used within a RevealProvider');
    }
    return context;
}
