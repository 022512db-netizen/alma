'use client';

import { createContext, useContext, useState, useCallback, useRef, type ReactNode } from 'react';

interface ChristmasContextType {
    isSnowing: boolean;
    enableChristmasForThread: (threadId: string) => void;
    setCurrentThread: (threadId: string | null) => void;
}

const ChristmasContext = createContext<ChristmasContextType | null>(null);

export function ChristmasProvider({ children }: { children: ReactNode }) {
    const [isSnowing, setIsSnowing] = useState(false);
    const christmasThreadsRef = useRef<Set<string>>(new Set());
    const currentThreadIdRef = useRef<string | null>(null);

    const enableChristmasForThread = useCallback((threadId: string) => {
        christmasThreadsRef.current.add(threadId);
        // If this is the current thread, start snowing
        if (currentThreadIdRef.current === threadId) {
            setIsSnowing(true);
        }
    }, []);

    const setCurrentThread = useCallback((threadId: string | null) => {
        currentThreadIdRef.current = threadId;
        // Check if this thread has Christmas enabled
        if (threadId && christmasThreadsRef.current.has(threadId)) {
            setIsSnowing(true);
        } else {
            setIsSnowing(false);
        }
    }, []);

    return <ChristmasContext.Provider value={{ isSnowing, enableChristmasForThread, setCurrentThread }}>{children}</ChristmasContext.Provider>;
}

// eslint-disable-next-line react-refresh/only-export-components
export function useChristmas() {
    const context = useContext(ChristmasContext);
    if (!context) {
        throw new Error('useChristmas must be used within a ChristmasProvider');
    }
    return context;
}
