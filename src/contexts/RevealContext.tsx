import { createContext, useContext, useState, useCallback, ReactNode, useEffect } from 'react';

const INITIAL_DELAY = 0; // Wait after onboarding fades out before showing elements
const SIDEBAR_DELAY = 200;
const BUTTONS_DELAY = 200;
const CONTENT_DELAY = 200;
const MESSAGES_DELAY = 200;
const INPUT_DELAY = 200;
const FADE_DURATION = 1000;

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
    startReveal: () => void;
    skipReveal: () => void;
    hideAllImmediately: () => void;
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
        messagesVisible: initialRevealed,
        inputVisible: initialRevealed,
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
            messagesVisible: false,
            inputVisible: false,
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
            messagesVisible: true,
            inputVisible: true,
            isRevealing: false,
            fadeDuration: FADE_DURATION,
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
            fadeDuration: FADE_DURATION,
            immediate: true,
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
