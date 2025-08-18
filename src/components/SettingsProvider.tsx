import React, { createContext, useContext, useEffect, useState } from 'react';
import { AppSettings, settingsManager } from '@/lib/settings';
import { settingsSyncClient } from '@/lib/settingsSync';

interface SettingsContextType {
    settings: AppSettings | undefined;
    isLoading: boolean;
    updateSettings: (updates: Partial<AppSettings>) => Promise<void>;
}

const SettingsContext = createContext<SettingsContextType | undefined>(undefined);

export function SettingsProvider({ children }: { children: React.ReactNode }) {
    const [settings, setSettings] = useState<AppSettings | undefined>();
    const [isLoading, setIsLoading] = useState(true);

    useEffect(() => {
        (async () => {
            const settings = await settingsManager.getSettings();
            setSettings(settings);
            setIsLoading(false);
        })();
    }, []);

    useEffect(() => {
        // Initialize settings sync client
        settingsSyncClient.initialize();

        // Listen for settings changes from API settings manager
        const unsubscribeApi = settingsManager.addListener(newSettings => {
            setSettings(newSettings);
            setIsLoading(false);
        });

        // Listen for settings changes from WebSocket
        const unsubscribeWs = settingsSyncClient.addSettingsListener(message => {
            if (message.type === 'settings_updated') {
                // Update local settings without triggering save
                setSettings(message.data);
                setIsLoading(false);
            }
        });

        return () => {
            unsubscribeApi();
            unsubscribeWs();
        };
    }, []);

    const updateSettings = async (updates: Partial<AppSettings>) => {
        try {
            await settingsManager.updateSettings(updates);
        } catch (error) {
            console.error('Failed to update settings:', error);
            throw error;
        }
    };

    return <SettingsContext.Provider value={{ settings, isLoading, updateSettings }}>{children}</SettingsContext.Provider>;
}

export function useSettings() {
    const context = useContext(SettingsContext);
    if (context === undefined) {
        throw new Error('useSettings must be used within a SettingsProvider');
    }
    return context;
}
