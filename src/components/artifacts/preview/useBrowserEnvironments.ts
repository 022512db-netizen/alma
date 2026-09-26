/**
 * Edits the in-app browser's environments list. It lives in settings
 * (`browser.environments`), shared by every window.
 */
import { useCallback, useMemo, useRef } from 'react';
import { useSetAtom } from 'jotai';
import { toast } from 'sonner';
import i18n from '@/lib/i18n';
import { useSettings } from '@/hooks';
import { browserTabsAtom, closeEnvironmentTabs } from '@/atoms/browserTabs';
import { forgetPinsInEnvironment } from '@/lib/browserTabPins';
import { makeBrowserEnvId, nextBrowserEnvColor, normalizeBrowserEnvironments, type BrowserEnvironment } from '@/lib/browserEnvironments';

interface IabEnvBridge {
    clearEnvironment?: (envId: string) => Promise<{ success: boolean; error?: string }>;
}

export function useBrowserEnvironments() {
    const { settings, updateSettings } = useSettings();
    const setBrowserTabs = useSetAtom(browserTabsAtom);
    const envs = useMemo(() => normalizeBrowserEnvironments(settings?.browser?.environments), [settings?.browser?.environments]);
    const envsRef = useRef(envs);
    envsRef.current = envs;

    const save = useCallback((environments: BrowserEnvironment[]) => updateSettings({ browser: { environments } }), [updateSettings]);

    const create = useCallback(
        async (name: string, color?: string): Promise<BrowserEnvironment> => {
            const cur = envsRef.current;
            const env = { id: makeBrowserEnvId(cur), name: name.trim(), color: color ?? nextBrowserEnvColor(cur) };
            await save([...cur, env]);
            return env;
        },
        [save]
    );

    const update = useCallback(
        async (id: string, patch: Partial<Pick<BrowserEnvironment, 'name' | 'color'>>) => {
            await save(envsRef.current.map(e => (e.id === id ? { ...e, ...patch, name: (patch.name ?? e.name).trim() } : e)));
        },
        [save]
    );

    /** Close its tabs everywhere, forget its pins, erase its data, then drop it from the list. */
    const remove = useCallback(
        async (id: string) => {
            setBrowserTabs(prev => {
                const next: typeof prev = {};
                for (const [ws, state] of Object.entries(prev)) next[ws] = closeEnvironmentTabs(state, id);
                return next;
            });
            forgetPinsInEnvironment(id);
            await save(envsRef.current.filter(e => e.id !== id));
            // Let the closed tabs' <webview>s unmount before their session is wiped.
            await new Promise(r => setTimeout(r, 300));
            const bridge = (window as unknown as { almaIab?: IabEnvBridge }).almaIab;
            const res = await bridge?.clearEnvironment?.(id);
            if (res && !res.success) toast.error(i18n.t('artifactsUi.envClearFailed'), { description: res.error });
        },
        [save, setBrowserTabs]
    );

    const nameTaken = useCallback((name: string, exceptId?: string) => {
        const key = name.trim().toLowerCase();
        return key === 'default' || envsRef.current.some(e => e.id !== exceptId && e.name.toLowerCase() === key);
    }, []);

    return { envs, create, update, remove, nameTaken };
}
