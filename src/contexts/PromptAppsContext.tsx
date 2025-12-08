import { createContext, useContext, useState, useCallback, type ReactNode } from 'react';
import type { PromptApp } from '@/types/prompt-app';

interface PromptAppsContextValue {
    isManagerOpen: boolean;
    openManager: () => void;
    closeManager: () => void;
    runningApp: PromptApp | null;
    openRunner: (app: PromptApp) => void;
    closeRunner: () => void;
}

const PromptAppsContext = createContext<PromptAppsContextValue | null>(null);

export function PromptAppsProvider({ children }: { children: ReactNode }) {
    const [isManagerOpen, setIsManagerOpen] = useState(false);
    const [runningApp, setRunningApp] = useState<PromptApp | null>(null);

    const openManager = useCallback(() => setIsManagerOpen(true), []);
    const closeManager = useCallback(() => setIsManagerOpen(false), []);
    const openRunner = useCallback((app: PromptApp) => setRunningApp(app), []);
    const closeRunner = useCallback(() => setRunningApp(null), []);

    return (
        <PromptAppsContext.Provider
            value={{
                isManagerOpen,
                openManager,
                closeManager,
                runningApp,
                openRunner,
                closeRunner,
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
