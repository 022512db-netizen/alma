import { createContext, useContext, useState, useCallback, type ReactNode } from 'react';
import type { PromptApp } from '@/types/prompt-app';

interface PromptAppsContextValue {
    isManagerOpen: boolean;
    openManager: () => void;
    closeManager: () => void;
    openRunner: (app: PromptApp) => void;
}

const PromptAppsContext = createContext<PromptAppsContextValue | null>(null);

export function PromptAppsProvider({ children }: { children: ReactNode }) {
    const [isManagerOpen, setIsManagerOpen] = useState(false);

    const openManager = useCallback(() => setIsManagerOpen(true), []);
    const closeManager = useCallback(() => setIsManagerOpen(false), []);

    // Open prompt app in a new window via IPC
    const openRunner = useCallback((app: PromptApp) => {
        if (window.promptAppRunner?.open) {
            window.promptAppRunner.open(app);
        }
    }, []);

    return (
        <PromptAppsContext.Provider
            value={{
                isManagerOpen,
                openManager,
                closeManager,
                openRunner,
            }}
        >
            {children}
        </PromptAppsContext.Provider>
    );
}

// eslint-disable-next-line react-refresh/only-export-components
export function usePromptAppsContext() {
    const context = useContext(PromptAppsContext);
    if (!context) {
        throw new Error('usePromptAppsContext must be used within a PromptAppsProvider');
    }
    return context;
}
