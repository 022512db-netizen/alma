import { useCallback, useContext } from 'react';
import { toast } from 'sonner';
import { ArtifactWorkspaceContext } from '@/contexts/artifactWorkspaceContextDef';
import { referencesApiClient } from '@/services';
import { parseReferenceUri, type ResolvedReference } from '@/lib/references/core';
import { messageReferenceRoute } from '@/lib/references/messageNavigation';
import { useThreadJump } from '@/lib/threadJump';

/**
 * The one router for "open this reference": threads/messages navigate, files
 * open in the artifact sidebar (absolute-path fallback when the file lives in
 * another workspace), everything else jumps to its settings section. Works
 * from any page — the artifact-workspace context is optional. Thread
 * navigations remember where they left from, so the destination can offer
 * a way back (see threadJump.ts).
 */
export function useOpenReference() {
    const navigate = useThreadJump();
    const artifact = useContext(ArtifactWorkspaceContext);

    return useCallback(
        async (target: string | ResolvedReference) => {
            let resolved: ResolvedReference | null = null;
            try {
                resolved = typeof target === 'string' ? await referencesApiClient.resolve(target) : target;
            } catch (err) {
                toast.error(err instanceof Error ? err.message : String(err));
                return;
            }
            if (!resolved) return;
            if (!resolved.exists) {
                toast.error(`${resolved.title || resolved.uri} no longer exists`);
            }
            const nav = resolved.nav ?? {};
            if (nav.threadId && nav.messageId) {
                navigate(messageReferenceRoute(nav.threadId, nav.messageId));
                return;
            }

            if (resolved.kind === 'file') {
                const payload = (resolved.payload ?? {}) as { absolutePath?: string; relativePath?: string; workspaceId?: string; isDirectory?: boolean };
                if (artifact) {
                    const sameWorkspace = artifact.workspaceId && payload.workspaceId === artifact.workspaceId;
                    const pathToOpen = sameWorkspace ? payload.relativePath || '' : payload.absolutePath || '';
                    if (pathToOpen && !payload.isDirectory) {
                        artifact.setActiveTab('files');
                        artifact.setIsOpen(true);
                        artifact.selectFile(pathToOpen);
                        return;
                    }
                    if (payload.isDirectory) {
                        artifact.setActiveTab('files');
                        artifact.setIsOpen(true);
                        return;
                    }
                }
                if (nav.route) {
                    navigate(nav.route);
                    return;
                }
                toast.message(payload.absolutePath || resolved.title);
                return;
            }

            if (nav.route) {
                navigate(nav.route);
                return;
            }
            if (nav.settingsSection) {
                const target = nav.settingsAnchor ? `${nav.settingsSection}#${nav.settingsAnchor}` : nav.settingsSection;
                window.settingsWindow?.open(target).catch(err => console.warn('Failed to open settings window:', err));
                return;
            }
            const parsed = parseReferenceUri(resolved.uri);
            if (parsed?.kind === 'thread') navigate(`/chat/${parsed.id}`);
        },
        [navigate, artifact]
    );
}
