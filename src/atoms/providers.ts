import { atom } from 'jotai';
import type { ProviderConfig, ModelWithProvider } from '@/services';

// Atoms for global state management
export const selectedProviderAtom = atom<ProviderConfig | null>(null);
export const selectedModelAtom = atom<ModelWithProvider | null>(null);

// Derived atoms
export const availableModelsAtom = atom(get => {
    const selectedProvider = get(selectedProviderAtom);
    // This atom will be used with SWR hook to get models for selected provider
    return selectedProvider ? selectedProvider.id : null;
});

// Atom for managing provider sync state
export const providerSyncActiveAtom = atom<boolean>(false);
