import { useEffect, useState, useCallback } from 'react';
import { apiClient, ProviderConfig } from '@/services';
import { providerSyncClient } from '@/lib/providerSync';

export function useProviders() {
    const [providers, setProviders] = useState<ProviderConfig[]>([]);
    const [isLoading, setIsLoading] = useState(true);
    const [error, setError] = useState<string | null>(null);

    // Load providers from API
    const loadProviders = useCallback(async () => {
        try {
            setIsLoading(true);
            setError(null);
            const data = await apiClient.getProviders();
            setProviders(data);
        } catch (err) {
            console.error('Failed to load providers:', err);
            setError(err instanceof Error ? err.message : 'Failed to load providers');
        } finally {
            setIsLoading(false);
        }
    }, []);

    // Refresh providers without loading state
    const refreshProviders = useCallback(async () => {
        try {
            const data = await apiClient.getProviders();
            setProviders(data);
            setError(null);
        } catch (err) {
            console.error('Failed to refresh providers:', err);
            setError(err instanceof Error ? err.message : 'Failed to refresh providers');
        }
    }, []);

    useEffect(() => {
        // Initialize provider sync client
        providerSyncClient.initialize();

        // Listen for provider changes from WebSocket
        const unsubscribe = providerSyncClient.addProviderListener(message => {
            switch (message.type) {
                case 'provider_created':
                case 'provider_updated': {
                    const providerData = message.data as ProviderConfig;
                    setProviders(prev => {
                        const existing = prev.find(p => p.id === providerData.id);
                        if (existing) {
                            // Update existing provider
                            return prev.map(p => (p.id === providerData.id ? providerData : p));
                        } else {
                            // Add new provider
                            return [...prev, providerData];
                        }
                    });
                    break;
                }
                case 'provider_deleted': {
                    const { id } = message.data as { id: string };
                    setProviders(prev => prev.filter(p => p.id !== id));
                    break;
                }
            }
        });

        // Load initial providers
        loadProviders();

        return () => {
            unsubscribe();
        };
    }, [loadProviders]);

    return {
        providers,
        isLoading,
        error,
        loadProviders,
        refreshProviders,
    };
}
