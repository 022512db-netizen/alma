'use client';

import { createContext, useContext, useState, useCallback, useRef, type ReactNode } from 'react';

interface ChristmasContextType {
    isSnowing: boolean;
    isEffectEnabled: boolean;
    isMusicMuted: boolean;
    enableChristmasForThread: (threadId: string) => void;
    setCurrentThread: (threadId: string | null) => void;
    toggleEffect: () => void;
    toggleMusicMute: () => void;
    isChristmasThread: boolean;
}

const ChristmasContext = createContext<ChristmasContextType | null>(null);

export function ChristmasProvider({ children }: { children: ReactNode }) {
    const [isEffectEnabled, setIsEffectEnabled] = useState(true);
    const [isMusicMuted, setIsMusicMuted] = useState(true); // Start muted by default
    const [isChristmasThread, setIsChristmasThread] = useState(false);
    const christmasThreadsRef = useRef<Set<string>>(new Set());
    const currentThreadIdRef = useRef<string | null>(null);

    const enableChristmasForThread = useCallback((threadId: string) => {
        christmasThreadsRef.current.add(threadId);
        // If this is the current thread, mark as Christmas thread
        if (currentThreadIdRef.current === threadId) {
            setIsChristmasThread(true);
        }
    }, []);

    const setCurrentThread = useCallback((threadId: string | null) => {
        currentThreadIdRef.current = threadId;
        // Check if this thread has Christmas enabled
        const hasChristmas = threadId ? christmasThreadsRef.current.has(threadId) : false;
        setIsChristmasThread(hasChristmas);
    }, []);

    const toggleEffect = useCallback(() => {
        setIsEffectEnabled(prev => !prev);
    }, []);

    const toggleMusicMute = useCallback(() => {
        setIsMusicMuted(prev => !prev);
    }, []);

    // Only show snow if it's a Christmas thread AND effects are enabled
    const isSnowing = isChristmasThread && isEffectEnabled;

    return (
        <ChristmasContext.Provider
            value={{
                isSnowing,
                isEffectEnabled,
                isMusicMuted,
                enableChristmasForThread,
                setCurrentThread,
                toggleEffect,
                toggleMusicMute,
                isChristmasThread,
            }}
        >
            {children}
        </ChristmasContext.Provider>
    );
}

// eslint-disable-next-line react-refresh/only-export-components
export function useChristmas() {
    const context = useContext(ChristmasContext);
    if (!context) {
        throw new Error('useChristmas must be used within a ChristmasProvider');
    }
    return context;
}
