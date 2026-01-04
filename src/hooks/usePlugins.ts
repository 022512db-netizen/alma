import useSWR from 'swr';
import { pluginsApiClient, type PluginInfo } from '@/services';

export function usePlugins() {
    const {
        data: plugins,
        error,
        isLoading,
        mutate,
    } = useSWR<PluginInfo[]>('plugins', () => pluginsApiClient.getPlugins(), {
        revalidateOnFocus: false,
        dedupingInterval: 5000,
    });

    const enablePlugin = async (id: string) => {
        try {
            const updatedPlugin = await pluginsApiClient.enablePlugin(id);
            mutate(
                plugins?.map(p => (p.id === id ? updatedPlugin : p)),
                false
            );
            return updatedPlugin;
        } catch (error) {
            console.error('Failed to enable plugin:', error);
            throw error;
        }
    };

    const disablePlugin = async (id: string) => {
        try {
            const updatedPlugin = await pluginsApiClient.disablePlugin(id);
            mutate(
                plugins?.map(p => (p.id === id ? updatedPlugin : p)),
                false
            );
            return updatedPlugin;
        } catch (error) {
            console.error('Failed to disable plugin:', error);
            throw error;
        }
    };

    const uninstallPlugin = async (id: string) => {
        try {
            await pluginsApiClient.uninstallPlugin(id);
            mutate(
                plugins?.filter(p => p.id !== id),
                false
            );
        } catch (error) {
            console.error('Failed to uninstall plugin:', error);
            throw error;
        }
    };

    const refreshPlugins = async () => {
        try {
            const refreshedPlugins = await pluginsApiClient.refreshPlugins();
            mutate(refreshedPlugins, false);
            return refreshedPlugins;
        } catch (error) {
            console.error('Failed to refresh plugins:', error);
            throw error;
        }
    };

    return {
        plugins: plugins ?? [],
        isLoading,
        error,
        enablePlugin,
        disablePlugin,
        uninstallPlugin,
        refreshPlugins,
        mutate,
    };
}

export function usePlugin(id: string | null) {
    const {
        data: plugin,
        error,
        isLoading,
        mutate,
    } = useSWR<PluginInfo>(
        id ? `plugin-${id}` : null,
        // Fetcher is only called when key is truthy, so id is guaranteed to be non-null
        () => pluginsApiClient.getPlugin(id!),
        { revalidateOnFocus: false }
    );

    const updateSettings = async (settings: Record<string, unknown>) => {
        if (!id) return;
        try {
            const updatedSettings = await pluginsApiClient.updatePluginSettings(id, settings);
            mutate(plugin ? { ...plugin, settings: updatedSettings } : undefined, false);
            return updatedSettings;
        } catch (error) {
            console.error('Failed to update plugin settings:', error);
            throw error;
        }
    };

    const grantPermission = async (permission: string) => {
        if (!id) return;
        try {
            const updatedPermissions = await pluginsApiClient.updatePluginPermission(id, {
                permission,
                status: 'granted',
            });
            mutate(plugin ? { ...plugin, permissions: updatedPermissions } : undefined, false);
            return updatedPermissions;
        } catch (error) {
            console.error('Failed to grant permission:', error);
            throw error;
        }
    };

    const denyPermission = async (permission: string) => {
        if (!id) return;
        try {
            const updatedPermissions = await pluginsApiClient.updatePluginPermission(id, {
                permission,
                status: 'denied',
            });
            mutate(plugin ? { ...plugin, permissions: updatedPermissions } : undefined, false);
            return updatedPermissions;
        } catch (error) {
            console.error('Failed to deny permission:', error);
            throw error;
        }
    };

    return {
        plugin,
        isLoading,
        error,
        updateSettings,
        grantPermission,
        denyPermission,
        mutate,
    };
}
