import { useEffect } from 'react';
import useSWR from 'swr';
import { pluginsApiClient, PluginUpdateInfo } from '@/services/pluginsApiClient';
import { settingsSyncClient } from '@/lib/settingsSync';

/**
 * Available plugin updates, kept live across windows.
 *
 * Reads the main process's last known snapshot on mount (no registry fetch),
 * then follows `plugin_updates_available` broadcasts pushed by the periodic
 * checker and by manual checks/updates in any window.
 */
export function usePluginUpdates(): PluginUpdateInfo[] {
    const { data, mutate } = useSWR<PluginUpdateInfo[]>('plugin-updates-known', () => pluginsApiClient.getKnownUpdates(), {
        revalidateOnFocus: false,
        dedupingInterval: 60000,
    });

    useEffect(() => {
        settingsSyncClient.initialize();
        return settingsSyncClient.addSettingsListener(message => {
            if (message.type === 'plugin_updates_available') {
                mutate(message.data, { revalidate: false });
            }
        });
    }, [mutate]);

    return data ?? [];
}
