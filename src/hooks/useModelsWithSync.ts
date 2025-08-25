import { providerSyncClient } from '@/lib/providerSync';
import { useModels } from './useModels';
import { useEffect } from 'react';
import { providerSyncActiveAtom } from '@/atoms/providers';
import { useAtom } from 'jotai';
import { useModelUsage } from './useModelUsage';

export function useModelsWithSync() {
    const { models, mutate: mutateModels } = useModels();
    const [syncActive, setSyncActive] = useAtom(providerSyncActiveAtom);
    const { sortModelsByUsage } = useModelUsage();

    useEffect(() => {
        providerSyncClient.initialize();
        setSyncActive(true);

        const unsubscribe = providerSyncClient.addProviderListener(message => {
            switch (message.type) {
                case 'provider_created':
                case 'provider_updated':
                case 'provider_deleted': {
                    mutateModels();
                    break;
                }
            }
        });

        return () => {
            unsubscribe();
            setSyncActive(false);
        };
    }, [mutateModels, setSyncActive]);

    return {
        models: sortModelsByUsage(models),
        syncActive,
    };
}
