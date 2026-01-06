import { useEffect } from 'react';
import { useAtom } from 'jotai';
import { providerSyncClient } from '@/lib/providerSync';
import { providerSyncActiveAtom } from '@/atoms/providers';
import { useProviders } from './useProviders';

export function useProvidersWithSync() {
    const { providers, mutate } = useProviders();
    const [syncActive, setSyncActive] = useAtom(providerSyncActiveAtom);

    useEffect(() => {
        // Initialize provider sync client
        providerSyncClient.initialize();
        setSyncActive(true);

        // Listen for provider changes from WebSocket
        const unsubscribe = providerSyncClient.addProviderListener(message => {
            switch (message.type) {
                case 'provider_created':
                case 'provider_updated':
                case 'provider_deleted': {
                    mutate();
                    break;
                }
            }
        });

        return () => {
            unsubscribe();
            setSyncActive(false);
        };
    }, [mutate, setSyncActive]);

    return {
        providers,
        syncActive,
        mutate,
    };
}
