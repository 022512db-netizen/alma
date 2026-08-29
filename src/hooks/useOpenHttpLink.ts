import { useCallback, useContext } from 'react';
import { useSetAtom } from 'jotai';
import { ArtifactWorkspaceContext } from '@/contexts/artifactWorkspaceContextDef';
import { browserTabsAtom, makeBlankTab } from '@/atoms/browserTabs';
import { useSettings } from '@/hooks';

/**
 * The one click-handler for http(s) links in chat content.
 *
 * Evidence the assistant cites should stay verifiable INSIDE Alma: opening it
 * in the dock's built-in browser keeps the thread, the page, and the @-capture
 * loop (select text → reference chip) on one screen. The system browser is one
 * modifier away (Cmd/Ctrl+click), or permanently via the
 * chat.openLinksInApp setting.
 *
 * Falls back to the system browser when there is no dock context to open
 * (e.g. outside a chat) or the user disabled in-app links.
 */
export function useOpenHttpLink() {
    const artifact = useContext(ArtifactWorkspaceContext);
    const setBrowserTabs = useSetAtom(browserTabsAtom);
    const { settings } = useSettings();
    const inAppEnabled = settings?.chat?.openLinksInApp !== false;

    return useCallback(
        (url: string, ev?: { metaKey?: boolean; ctrlKey?: boolean }): void => {
            const forceExternal = Boolean(ev && (ev.metaKey || ev.ctrlKey));
            if (!inAppEnabled || forceExternal || !artifact) {
                window.systemFile?.openExternal(url).catch(err => console.error('Failed to open external URL:', err));
                return;
            }
            const key = artifact.workspaceId || '__none__';
            setBrowserTabs(prev => {
                const cur = prev[key] ?? { tabs: [], activeTabId: '' };
                const tab = { ...makeBlankTab(), url, loading: true, origin: 'user' as const };
                return { ...prev, [key]: { tabs: [...cur.tabs, tab], activeTabId: tab.id } };
            });
            artifact.setIsOpen(true);
            artifact.setActiveTab('preview');
        },
        [artifact, setBrowserTabs, inAppEnabled]
    );
}
