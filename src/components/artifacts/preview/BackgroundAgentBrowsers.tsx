import { memo, useCallback } from 'react';
import { useAtom, useAtomValue } from 'jotai';
import { agentBrowsingWorkspacesAtom, browserTabsAtom, type BrowserTab } from '@/atoms/browserTabs';
import { BrowserTabView } from './BrowserTabView';
import { partitionForEnv } from '@/lib/browserEnvironments';

interface IabRegisterBridge {
    register: (workspaceId: string, webContentsId: number, meta?: { userOwned?: boolean }) => Promise<unknown>;
}

/**
 * Keeps the agent's sidebar tab alive for workspaces that are NOT on screen.
 *
 * The agent only ever browses in the sidebar browser. PreviewContainer renders
 * the current workspace's tabs only, so an agent working in a background thread
 * (or one whose thread the user just left) would lose its page. This host parks
 * each such workspace's agent tab invisibly inside the viewport — still
 * painting, so screenshots and the floating PIP mirror stay live — and binds it
 * to `alma iab` for that workspace. When the user switches to the workspace,
 * PreviewContainer takes the tab over (the page reloads from its last URL).
 */
export const BackgroundAgentBrowsers = memo(function BackgroundAgentBrowsers({
    currentWorkspaceId,
    width,
    height,
}: {
    currentWorkspaceId: string | null;
    width: number;
    height: number;
}) {
    const workspaces = useAtomValue(agentBrowsingWorkspacesAtom);
    const [browserTabs, setBrowserTabs] = useAtom(browserTabsAtom);

    const updateTab = useCallback(
        (workspaceId: string, tabId: string, patch: Partial<BrowserTab>) => {
            setBrowserTabs(prev => {
                const s = prev[workspaceId];
                if (!s) return prev;
                return { ...prev, [workspaceId]: { ...s, tabs: s.tabs.map(t => (t.id === tabId ? { ...t, ...patch } : t)) } };
            });
        },
        [setBrowserTabs]
    );

    const parked = workspaces
        .filter(ws => ws !== currentWorkspaceId)
        .map(ws => {
            const s = browserTabs[ws];
            const tab = s?.tabs.find(t => t.id === s.agentTabId && !t.pinned && !!t.url);
            return tab ? { ws, tab } : null;
        })
        .filter((x): x is { ws: string; tab: BrowserTab } => x !== null);

    if (parked.length === 0) return null;

    return (
        <>
            {parked.map(({ ws, tab }) => (
                <div
                    key={ws}
                    aria-hidden
                    // Same parking as the sidebar's keep-alive host: inside the
                    // viewport at real size (an off-screen guest stops producing
                    // frames), invisible, and never taking a click.
                    style={{ position: 'fixed', left: 60, top: 60, width, height, zIndex: -1, opacity: 0, pointerEvents: 'none' }}
                >
                    <BrowserTabView
                        key={`${tab.id}:${tab.envId ?? ''}`}
                        tab={tab}
                        active
                        keepPainting
                        interactive={false}
                        partition={partitionForEnv(tab.envId)}
                        onNavState={patch => updateTab(ws, tab.id, patch)}
                        onReady={wcId => {
                            const iab = (window as unknown as { almaIab?: IabRegisterBridge }).almaIab;
                            void iab?.register(ws, wcId, { userOwned: false });
                        }}
                    />
                </div>
            ))}
        </>
    );
});
