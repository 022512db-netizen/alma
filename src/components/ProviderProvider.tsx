import React, { createContext, useContext } from 'react';
import { ProviderConfig } from '@/lib/api';
import { useProviders } from '@/lib/useProviders';

interface ProviderContextType {
    providers: ProviderConfig[];
    isLoading: boolean;
    error: string | null;
    loadProviders: () => Promise<void>;
    refreshProviders: () => Promise<void>;
}

const ProviderContext = createContext<ProviderContextType | undefined>(undefined);

export function ProviderProvider({ children }: { children: React.ReactNode }) {
    const providersData = useProviders();

    return <ProviderContext.Provider value={providersData}>{children}</ProviderContext.Provider>;
}

export function useProviderContext() {
    const context = useContext(ProviderContext);
    if (context === undefined) {
        throw new Error('useProviderContext must be used within a ProviderProvider');
    }
    return context;
}
