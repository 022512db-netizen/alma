import useSWR from 'swr';
import { useEffect, useRef } from 'react';
import { AppSettings } from '@/types';
import { settingsApiService } from '@/services/settingsApiService';
import { settingsSyncClient } from '@/lib/settingsSync';
import i18n from '@/lib/i18n';
import { setPreferredTranslationTarget } from '@/lib/inlineTranslation';

// Custom hook that combines SWR for settings management with WebSocket sync
export function useSettings() {
    const {
        data: settings,
        error,
        isLoading,
        mutate,
    } = useSWR('/api/settings', async () => await settingsApiService.loadSettings(), {
        revalidateOnFocus: false,
        revalidateOnReconnect: true,
        // Dozens of instances mount while a thread scrolls (every markdown
        // block reads settings); don't let each fresh mount refetch — updates
        // arrive over the settings WebSocket anyway.
        dedupingInterval: 10000,
    });

    useEffect(() => {
        if (settings?.general?.language) {
            i18n.changeLanguage(settings.general.language);
        }
    }, [settings?.general?.language]);

    useEffect(() => {
        setPreferredTranslationTarget(settings?.general?.translateTo);
    }, [settings?.general?.translateTo]);

    // Track whether the first SWR load has settled (success or error). WS
    // `settings_updated` messages that arrive before this point would
    // clobber the loading state with whatever a sibling window happens to
    // be broadcasting — including its own defaults-after-error if that
    // window hit a transient API failure first.
    const initialLoadSettledRef = useRef(false);
    useEffect(() => {
        if (!isLoading) {
            initialLoadSettledRef.current = true;
        }
    }, [isLoading]);

    // Setup WebSocket synchronization
    useEffect(() => {
        // Initialize settings sync client
        settingsSyncClient.initialize();

        // Listen for settings changes from WebSocket
        const unsubscribeWs = settingsSyncClient.addSettingsListener(message => {
            if (message.type === 'settings_updated') {
                if (!initialLoadSettledRef.current) return;
                // Normalize before caching: broadcast data has NOT gone through the
                // load path's defaults/type coercion, so a corrupted field (e.g. an
                // object where a number is expected) would otherwise reach the UI raw
                // and crash a settings tab with React error #31.
                mutate(settingsApiService.applyDefaultsAndNormalize(message.data), false);
            }
        });

        return () => {
            unsubscribeWs();
        };
    }, [mutate]);

    const updateSettings = async (updates: Partial<AppSettings> | AppSettings) => {
        if (!settings) throw new Error('Settings not loaded');

        // If updates is a complete AppSettings object, use it directly; otherwise merge
        const updatedSettings = { ...settings, ...updates };

        // Optimistic update
        mutate(updatedSettings, false);

        try {
            // Save to backend
            const savedSettings = await settingsApiService.saveSettings(updatedSettings);

            // Update SWR cache with server response
            mutate(savedSettings, false);

            return savedSettings;
        } catch (error) {
            // Revert optimistic update on error
            mutate(settings, false);
            throw error;
        }
    };

    const resetSettings = async () => {
        try {
            const defaultSettings = await settingsApiService.resetSettings();
            mutate(defaultSettings, false);
            return defaultSettings;
        } catch (error) {
            console.error('Failed to reset settings:', error);
            throw error;
        }
    };

    const exportSettings = (): string => {
        if (!settings) throw new Error('Settings not loaded');
        return JSON.stringify(settings, null, 2);
    };

    const importSettings = async (settingsJson: string): Promise<AppSettings> => {
        try {
            const importedSettings = JSON.parse(settingsJson);
            // Save imported settings
            const savedSettings = await settingsApiService.saveSettings(importedSettings);
            // Force revalidation to ensure all components update
            await mutate();
            return savedSettings;
        } catch (error) {
            console.error('Failed to import settings:', error);
            throw new Error('Invalid settings file format');
        }
    };

    return {
        settings,
        isLoading,
        error,
        updateSettings,
        resetSettings,
        exportSettings,
        importSettings,
        mutate, // Expose mutate for manual cache updates
    };
}
