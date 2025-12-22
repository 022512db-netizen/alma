'use client';

import { createContext, useContext, useState, useCallback, type ReactNode } from 'react';

interface ChristmasContextType {
    isSnowing: boolean;
    startSnowing: () => void;
    stopSnowing: () => void;
}

const ChristmasContext = createContext<ChristmasContextType | null>(null);

export function ChristmasProvider({ children }: { children: ReactNode }) {
    const [isSnowing, setIsSnowing] = useState(false);

    const startSnowing = useCallback(() => {
        setIsSnowing(true);
    }, []);

    const stopSnowing = useCallback(() => {
        setIsSnowing(false);
    }, []);

    return <ChristmasContext.Provider value={{ isSnowing, startSnowing, stopSnowing }}>{children}</ChristmasContext.Provider>;
}

// eslint-disable-next-line react-refresh/only-export-components
export function useChristmas() {
    const context = useContext(ChristmasContext);
    if (!context) {
        throw new Error('useChristmas must be used within a ChristmasProvider');
    }
    return context;
}
