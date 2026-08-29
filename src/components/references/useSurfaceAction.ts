import { useCallback, useContext } from 'react';
import { useNavigate } from 'react-router-dom';
import { useSetAtom } from 'jotai';
import { toast } from 'sonner';
import i18n from '@/lib/i18n';
import { ArtifactWorkspaceContext } from '@/contexts/artifactWorkspaceContextDef';
import { browserTabsAtom, makeBlankTab } from '@/atoms/browserTabs';
import { workspaceApiClient } from '@/services';
import type { ReferenceSurfaceAction, ResolvedReference } from '@/lib/references/core';
import { useOpenReference } from './useOpenReference';

/**
 * Execute a workbench-surface action for a resolved @object: the button on the
 * object's page says what to do, this hook routes it to the RIGHT Alma surface
 * (sidebar Terminal, Settings section, Files editor, in-app Browser, a route)
 * so the user's work stays inside Alma while the system layer does the work.
 */
export function useSurfaceAction() {
    const artifact = useContext(ArtifactWorkspaceContext);
    const navigate = useNavigate();
    const setBrowserTabs = useSetAtom(browserTabsAtom);
    const openReference = useOpenReference();

    return useCallback(
        async (action: ReferenceSurfaceAction, resolved: ResolvedReference) => {
            const p = action.params ?? {};

            switch (action.surface) {
                case 'terminal-ssh': {
                    if (!artifact?.workspaceId) {
                        toast.error(i18n.t('references.surfaceActions.needWorkspace'));
                        return;
                    }
                    artifact.setIsOpen(true);
                    artifact.setActiveTab('terminal');
                    const sessionId = await artifact.createTerminal();
                    if (sessionId && p.sshTarget) {
                        // Give the pty shell a beat to print its prompt before typing.
                        const target = p.sshTarget;
                        setTimeout(() => {
                            workspaceApiClient.sendTerminalInput(sessionId, `ssh ${target}\n`).catch(err => {
                                console.warn('[SurfaceAction] failed to send ssh command:', err);
                            });
                        }, 600);
                    }
                    return;
                }

                case 'files': {
                    // Delegate to the reference router — it already handles
                    // cross-workspace absolute paths and directory fallbacks.
                    await openReference(resolved);
                    return;
                }

                case 'browser': {
                    if (!p.url) return;
                    const url = p.url;
                    const key = artifact?.workspaceId || '__none__';
                    setBrowserTabs(prev => {
                        const cur = prev[key] ?? { tabs: [], activeTabId: '' };
                        const tab = { ...makeBlankTab(), url, loading: true };
                        return { ...prev, [key]: { tabs: [...cur.tabs, tab], activeTabId: tab.id } };
                    });
                    if (artifact) {
                        artifact.setIsOpen(true);
                        artifact.setActiveTab('preview');
                    }
                    return;
                }

                case 'settings': {
                    if (!p.settingsSection) return;
                    const target = p.settingsAnchor ? `${p.settingsSection}#${p.settingsAnchor}` : p.settingsSection;
                    window.settingsWindow?.open(target).catch(err => console.warn('Failed to open settings window:', err));
                    return;
                }

                case 'route': {
                    if (p.route) navigate(p.route);
                    return;
                }
            }
        },
        [artifact, navigate, setBrowserTabs, openReference]
    );
}
