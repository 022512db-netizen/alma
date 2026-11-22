import { ReactNode, useState, useCallback, useEffect, useRef } from 'react';
import { useAtom } from 'jotai';
import { useSettings } from '@/hooks';
import { browserTabsAtom, makeTabId } from '@/atoms/browserTabs';
import { getDockSessionStore, restoreBrowserTabs, snapshotBrowserTabs } from '@/lib/dockSession';
import { ArtifactWorkspaceContext, type ArtifactSidebarTab, type StreamingFile, type TerminalSession } from './artifactWorkspaceContextDef';
import { ARTIFACT_PANEL_DEFAULTS } from '@/types/artifact';
import { onLayoutReset } from '@/lib/layoutReset';
import { workspaceApiClient, type FileTreeNode, type PreviewServerInfo } from '@/services/workspaceApiClient';
import { chatApiClient } from '@/services';
import { publishWorkspaceFiles } from '@/lib/fileReference';
import { publishPreviewOpener } from '@/lib/previewLink';
import { isAbsoluteFilePath, workspaceRelativePath } from '@/lib/workspaceRelativePath';
import type { PresentationToolProgress } from '@/lib/presentationToolProgress';

// Module-level state to persist across component remounts (e.g., React StrictMode)
let globalInitializedWorkspaceId: string | null = null;
let globalInitializedThreadId: string | null = null;
let globalInitializing = false;

// Latest workspace/thread requested while a full init was already running. The init
// guard used to silently DROP such requests, which left the context bound to the
// previous thread's workspace until a full page reload (the recurring "Artifact Sidebar
// won't expand" bug). We now park the latest request here and drain it when the in-flight
// init finishes, so the newest target always wins.
type PendingInit = {
    newWorkspaceId: string;
    newWorkspacePath: string;
    enableArtifacts: boolean;
    initialShowHiddenFiles?: boolean;
    newThreadId: string | null;
};
let globalPendingInit: PendingInit | null = null;

// Per-workspace sidebar state persistence using localStorage. Only the tab is
// remembered per workspace: whether the dock is OPEN belongs to a thread (see
// the pinned threads below), so a project's threads stop sharing one open dock.
type WorkspaceSidebarState = {
    activeTab: ArtifactSidebarTab;
};

const SIDEBAR_STATE_STORAGE_KEY = 'alma:workspace-sidebar-states';

// Threads the person pinned the dock to. Switching threads always closes the
// dock — each thread opens as a whole-page conversation — except a pinned
// thread comes back with its dock open (Been: carrying an open dock from
// thread to thread in a project felt like too big a move on a slow machine).
const PINNED_THREADS_STORAGE_KEY = 'alma:artifact-sidebar-pinned-threads';
const MAX_PINNED_THREADS = 500;

function readPinnedThreads(): string[] {
    try {
        const stored = localStorage.getItem(PINNED_THREADS_STORAGE_KEY);
        const parsed: unknown = stored ? JSON.parse(stored) : [];
        return Array.isArray(parsed) ? parsed.filter((id): id is string => typeof id === 'string') : [];
    } catch {
        return [];
    }
}

function writePinnedThreads(ids: string[]): void {
    try {
        localStorage.setItem(PINNED_THREADS_STORAGE_KEY, JSON.stringify(ids.slice(-MAX_PINNED_THREADS)));
    } catch {
        // Ignore storage errors
    }
}

// Byte cap requested when the user chooses "preview anyway" on a large file. The server
// clamps this to its own hard cap, so this is just an upper-bound hint.
const LARGE_FILE_PREVIEW_MAX_BYTES = 5 * 1024 * 1024;

function getSidebarStates(): Record<string, WorkspaceSidebarState> {
    try {
        const stored = localStorage.getItem(SIDEBAR_STATE_STORAGE_KEY);
        return stored ? JSON.parse(stored) : {};
    } catch {
        return {};
    }
}

function saveSidebarState(workspaceId: string, state: WorkspaceSidebarState): void {
    try {
        const states = getSidebarStates();
        states[workspaceId] = state;
        localStorage.setItem(SIDEBAR_STATE_STORAGE_KEY, JSON.stringify(states));
    } catch {
        // Ignore storage errors
    }
}

function getSidebarState(workspaceId: string): WorkspaceSidebarState | null {
    const states = getSidebarStates();
    return states[workspaceId] || null;
}

export function ArtifactWorkspaceProvider({ children }: { children: ReactNode }) {
    const { settings, updateSettings } = useSettings();

    // Workspace state
    const [workspaceId, setWorkspaceId] = useState<string | null>(null);
    const [workspacePath, setWorkspacePath] = useState<string | null>(null);
    const [isArtifactModeEnabled, setIsArtifactModeEnabled] = useState(false);
    const [currentThreadId, setCurrentThreadId] = useState<string | null>(null);

    // Sidebar state
    const [isOpen, setIsOpenState] = useState(false);
    // Not persisted: coming back to a chat whose messages were hidden would
    // read as the app having lost them.
    const [isFocusMode, setFocusModeState] = useState(false);
    const setFocusMode = useCallback((focus: boolean) => {
        setFocusModeState(focus);
        if (focus) setIsOpenState(true);
    }, []);
    const [userDismissedSidebar, setUserDismissedSidebar] = useState(false);
    const [width, setWidthState] = useState<number>(settings?.ui?.artifactPanelWidth || ARTIFACT_PANEL_DEFAULTS.defaultWidth);
    const [isResizing, setIsResizing] = useState(false);
    const [activeTab, setActiveTabState] = useState<ArtifactSidebarTab>('files');
    const [pinnedThreadIds, setPinnedThreadIds] = useState<string[]>(readPinnedThreads);
    const widthRef = useRef(width);
    // The in-app browser's tabs (per workspace). Read here only to remember
    // them across a relaunch (lib/dockSession.ts) and to seed them back.
    const [browserTabs, setBrowserTabs] = useAtom(browserTabsAtom);
    // A file to reopen once the context is bound to its workspace (relaunch resume).
    // State, not a ref: initWorkspace sets it after awaits, i.e. after the render that
    // already carried the new workspaceId, so only a state change re-runs the reopen effect.
    const [pendingResumeFile, setPendingResumeFile] = useState<{ workspaceId: string; path: string } | null>(null);
    const lastWidthChangeTime = useRef<number>(0);

    // File tree state
    const [fileTree, setFileTree] = useState<FileTreeNode[]>([]);
    const [isLoadingFiles, setIsLoadingFiles] = useState(false);
    const [selectedFilePath, setSelectedFilePath] = useState<string | null>(null);
    const [selectedFileRevision, setSelectedFileRevision] = useState(0);
    const [presentationProgress, setPresentationProgress] = useState<PresentationToolProgress | null>(null);
    const [isExternalFile, setIsExternalFile] = useState(false);
    // The selected file is no longer on disk (moved or deleted after it was listed or opened).
    const [selectedFileMissing, setSelectedFileMissing] = useState(false);
    // Sequences tree fetches: a file_change burst starts several, and only the newest may land.
    const fileTreeRequestSeqRef = useRef(0);
    const fileTreeRefreshTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const [explorerCollapsed, setExplorerCollapsed] = useState(false);
    const [showHiddenFiles, setShowHiddenFilesState] = useState(false);
    // Ref to track latest showHiddenFiles value for use in callbacks
    const showHiddenFilesRef = useRef(false);

    // File content state
    const [selectedFileContent, setSelectedFileContent] = useState<string | null>(null);
    const [selectedFileLanguage, setSelectedFileLanguage] = useState<string | null>(null);
    const [isLoadingFileContent, setIsLoadingFileContent] = useState(false);
    // Large-file guard: byte size of the selected file, and whether it was withheld
    // (over the preview limit) or only partially read.
    const [selectedFileSize, setSelectedFileSize] = useState<number | null>(null);
    const [selectedFileTooLarge, setSelectedFileTooLarge] = useState(false);
    const [selectedFileTruncated, setSelectedFileTruncated] = useState(false);
    // Track current file request to handle race conditions
    const currentFileRequestRef = useRef<string | null>(null);

    // Streaming files state (files being written by Write tool)
    const [streamingFiles, setStreamingFiles] = useState<StreamingFile[]>([]);

    // Preview server state
    const [previewServer, setPreviewServer] = useState<PreviewServerInfo | null>(null);
    // Latest status, read by the published preview opener (a completed message's
    // preview chip resolves the open action at click time, not at render).
    const previewServerRef = useRef<PreviewServerInfo | null>(null);
    previewServerRef.current = previewServer;

    // Terminal state (multi-tab support)
    const [terminalSessions, setTerminalSessions] = useState<TerminalSession[]>([]);
    const [activeTerminalId, setActiveTerminalId] = useState<string | null>(null);
    const terminalCounterRef = useRef(0);

    // WebSocket ref for workspace file watching
    const wsRef = useRef<WebSocket | null>(null);
    // WebSocket ref for preview server status
    const previewWsRef = useRef<WebSocket | null>(null);
    // Always-latest reference to initWorkspace, so the init routine can re-enter itself
    // to drain a parked request (globalPendingInit) without depending on its own identity.
    const initWorkspaceRef = useRef<
        ((workspaceId: string, workspacePath: string, enableArtifacts: boolean, initialShowHiddenFiles?: boolean, threadId?: string) => Promise<void>) | null
    >(null);

    // Send message callback (provided by Chat component)
    const [sendMessage, setSendMessageState] = useState<((message: string) => void) | null>(null);
    const setSendMessage = useCallback((fn: ((message: string) => void) | null) => {
        setSendMessageState(() => fn);
    }, []);

    // Generation state (provided by Chat component)
    const [isGenerating, setIsGenerating] = useState(false);

    // Sync width from settings (but not while resizing or shortly after local changes)
    useEffect(() => {
        const settingsWidth = settings?.ui?.artifactPanelWidth;
        const timeSinceLastChange = Date.now() - lastWidthChangeTime.current;
        if (isResizing) {
            return;
        }
        // Skip sync if width was changed locally within last 500ms
        if (timeSinceLastChange < 500) {
            return;
        }
        if (settingsWidth && Math.abs(settingsWidth - width) > 1) {
            setWidthState(settingsWidth);
        }
    }, [settings?.ui?.artifactPanelWidth, isResizing, width]);

    const setIsOpen = useCallback((open: boolean) => {
        setIsOpenState(open);
        if (!open) {
            setUserDismissedSidebar(true);
            // Focus mode only means something while the dock is on screen.
            // Left set after a close, it kept the composer floating over a
            // chat with no preview behind it — the state outlived the thing
            // it described.
            setFocusModeState(false);
            // Hand back any width the window grew to make room for the dock.
            // Main restores only if the window is still exactly as it left it
            // after widening. Thread-switch cleanup closes via setIsOpenState
            // on purpose so switching threads never bounces the window.
            void window.windowControls?.restoreAutoWidth?.();
        }
    }, []);

    const setSidebarPinned = useCallback((threadId: string, pinned: boolean) => {
        setPinnedThreadIds(prev => {
            const without = prev.filter(id => id !== threadId);
            const next = pinned ? [...without, threadId] : without;
            writePinnedThreads(next);
            return next;
        });
    }, []);

    const setActiveTab = useCallback(
        (tab: ArtifactSidebarTab) => {
            setActiveTabState(tab);
            // Persist state for current workspace
            if (workspaceId) {
                saveSidebarState(workspaceId, { activeTab: tab });
            }
        },
        [workspaceId]
    );

    // Set show hidden files and notify WebSocket
    const setShowHiddenFiles = useCallback(
        (show: boolean) => {
            setShowHiddenFilesState(show);
            showHiddenFilesRef.current = show;
            // Send message to WebSocket to update file tree
            if (wsRef.current && wsRef.current.readyState === WebSocket.OPEN) {
                wsRef.current.send(JSON.stringify({ type: 'set_show_hidden_files', showHiddenFiles: show }));
            }
            // Persist to thread metadata
            if (currentThreadId) {
                chatApiClient
                    .updateThread(currentThreadId, {
                        metadata: { showHiddenFiles: show },
                        skipUpdatedAt: true,
                    })
                    .catch(error => {
                        console.error('[ArtifactWorkspace] Failed to persist showHiddenFiles:', error);
                    });
            }
        },
        [currentThreadId]
    );

    const setWidth = useCallback((newWidth: number) => {
        const constrainedWidth = Math.max(ARTIFACT_PANEL_DEFAULTS.minWidth, newWidth);
        widthRef.current = constrainedWidth;
        lastWidthChangeTime.current = Date.now(); // Mark time of local change
        setWidthState(constrainedWidth);
    }, []);

    // Divider double-click: default width, persisted right away. Stamps the
    // local-change time so the settings→state sync above does not snap the
    // dock back to the dragged width while the save is in flight.
    const resetWidth = useCallback(() => {
        const target = ARTIFACT_PANEL_DEFAULTS.defaultWidth;
        widthRef.current = target;
        lastWidthChangeTime.current = Date.now();
        setWidthState(target);
        if (settings && settings.ui?.artifactPanelWidth !== target) {
            updateSettings({ ui: { ...settings.ui, artifactPanelWidth: target } });
        }
    }, [settings, updateSettings]);

    // Whole-layout reset (lib/layoutReset.ts) persists both widths itself;
    // follow it locally so the dock moves in the same frame as the sidebar.
    useEffect(
        () =>
            onLayoutReset(() => {
                widthRef.current = ARTIFACT_PANEL_DEFAULTS.defaultWidth;
                lastWidthChangeTime.current = Date.now();
                setWidthState(ARTIFACT_PANEL_DEFAULTS.defaultWidth);
            }),
        []
    );

    const handleSetIsResizing = useCallback(
        (resizing: boolean) => {
            const currentWidth = widthRef.current;
            setIsResizing(resizing);
            // Save width to settings when resizing ends (use ref to get latest value)
            if (!resizing && settings && currentWidth !== settings.ui?.artifactPanelWidth) {
                // Update timestamp to prevent sync from overwriting
                lastWidthChangeTime.current = Date.now();
                updateSettings({
                    ui: {
                        ...settings.ui,
                        artifactPanelWidth: currentWidth,
                    },
                });
            }
        },
        [settings, updateSettings]
    );

    // Remember what the dock shows while it is open on a thread, so an update's
    // restart can put it back (lib/dockSession.ts). Closing the dock on the
    // thread forgets it — that close is a decision. A thread switch is not a
    // close: cleanup() clears currentThreadId in the same batch it closes the
    // dock, so the effect sees no thread and leaves the record alone.
    useEffect(() => {
        if (!currentThreadId || !workspaceId) return;
        const store = getDockSessionStore();
        if (!isOpen) {
            if (userDismissedSidebar) store.remove(currentThreadId);
            return;
        }
        // Browser tab loading/title churn re-runs this often; coalesce writes.
        const timer = setTimeout(() => {
            store.save(currentThreadId, { workspaceId, activeTab, selectedFilePath, ...snapshotBrowserTabs(browserTabs[workspaceId]) });
        }, 300);
        return () => clearTimeout(timer);
    }, [isOpen, userDismissedSidebar, currentThreadId, workspaceId, activeTab, selectedFilePath, browserTabs]);

    // Fetch file tree
    // targetWorkspaceId parameter allows explicit workspace specification to avoid race conditions
    const refreshFileTree = useCallback(
        async (targetWorkspaceId?: string) => {
            const wsId = targetWorkspaceId ?? workspaceId;
            if (!wsId) return;

            // Verify this is still the current workspace to prevent stale updates
            if (globalInitializedWorkspaceId !== wsId) {
                console.log('[ArtifactWorkspace] refreshFileTree skipped - workspace changed:', wsId, '!==', globalInitializedWorkspaceId);
                return;
            }

            // Responses can arrive out of order (a slow listing of the tree before a move, a fast
            // one after it); letting an older one land last left a moved file's old entry in the
            // tree as a ghost (WuSix). Only the newest request may set the tree.
            const seq = ++fileTreeRequestSeqRef.current;
            setIsLoadingFiles(true);
            try {
                // Use ref to get latest showHiddenFiles value
                const data = await workspaceApiClient.getWorkspaceFiles(wsId, {
                    showHiddenFiles: showHiddenFilesRef.current,
                });
                // Double-check workspace hasn't changed during async operation
                if (globalInitializedWorkspaceId !== wsId) {
                    console.log('[ArtifactWorkspace] refreshFileTree result discarded - workspace changed');
                    return;
                }
                if (seq !== fileTreeRequestSeqRef.current) return;
                setFileTree(data.files);
            } catch (error) {
                console.error('Failed to fetch file tree:', error);
            } finally {
                if (seq === fileTreeRequestSeqRef.current) setIsLoadingFiles(false);
            }
        },
        [workspaceId]
    );

    // Expand-the-tree requests for the Files explorer (see revealPath below).
    const [revealPathRequest, setRevealPathRequest] = useState<{ path: string; nonce: number } | null>(null);

    // Select file and load content. Pass `maxBytes` to opt in to reading a large file
    // that would otherwise be withheld by the preview limit ("preview anyway").
    const selectFile = useCallback(
        async (rawPath: string, options?: { maxBytes?: number }) => {
            if (!workspaceId) return;

            // An absolute path inside this workspace is a project file: open it by its relative
            // path. Callers (end-of-turn cards, tool output) pass what the agent's shell printed,
            // so a file the agent had just moved within the project showed as "External" (WuSix).
            const insideRel = isAbsoluteFilePath(rawPath) ? workspaceRelativePath(rawPath, workspacePath) : null;
            const filePath = insideRel ? insideRel : rawPath;

            // Track this request to handle race conditions
            const requestId = filePath;
            currentFileRequestRef.current = requestId;

            // Absolute paths left are external files (outside the workspace) — previewed via
            // the absolute-path endpoints rather than the workspace-scoped ones.
            const external = isAbsoluteFilePath(filePath);

            setSelectedFilePath(filePath);
            setSelectedFileRevision(revision => revision + 1);
            setIsExternalFile(external);
            setSelectedFileMissing(false);
            // Open the tree down to the file's folder, so a file opened from a
            // link or card is already located when the explorer is shown
            // (Discord: Ethan Chi). A root-level file has nothing to expand.
            const parentDir = external ? '' : filePath.split('/').slice(0, -1).join('/');
            if (parentDir) setRevealPathRequest(prev => ({ path: parentDir, nonce: (prev?.nonce ?? 0) + 1 }));
            setIsLoadingFileContent(true);
            // Clear previous content immediately to avoid showing stale data
            setSelectedFileContent(null);
            setSelectedFileLanguage(null);
            setSelectedFileSize(null);
            setSelectedFileTooLarge(false);
            setSelectedFileTruncated(false);

            try {
                const data = external
                    ? await workspaceApiClient.getExternalFileContent(filePath, options)
                    : await workspaceApiClient.getWorkspaceFileContent(workspaceId, filePath, options);
                // Only update if this is still the current request (not superseded by another selection)
                if (currentFileRequestRef.current === requestId) {
                    setSelectedFileContent(data.content);
                    setSelectedFileLanguage(data.language);
                    setSelectedFileSize(data.size ?? null);
                    setSelectedFileTooLarge(data.tooLarge ?? false);
                    setSelectedFileTruncated(data.truncated ?? false);
                    setIsLoadingFileContent(false);
                }
            } catch (error) {
                console.error('Failed to load file content:', error);
                // Only update if this is still the current request
                if (currentFileRequestRef.current === requestId) {
                    // A 404 means the file is gone (moved or deleted since it was listed): say so
                    // instead of showing an empty preview.
                    setSelectedFileMissing((error as { status?: number } | null)?.status === 404);
                    setSelectedFileContent(null);
                    setSelectedFileLanguage(null);
                    setSelectedFileSize(null);
                    setSelectedFileTooLarge(false);
                    setSelectedFileTruncated(false);
                    setIsLoadingFileContent(false);
                }
            }
        },
        [workspaceId, workspacePath]
    );

    // Put the preview back to "select a file". Nothing else ever cleared the
    // selection short of switching threads, so a file opened from a reference
    // or a card sat in the Files tab for good. Bumping the request ref makes a
    // load still in flight for it land on nothing.
    const closeFile = useCallback(() => {
        currentFileRequestRef.current = null;
        setSelectedFilePath(null);
        setIsExternalFile(false);
        setSelectedFileMissing(false);
        setIsLoadingFileContent(false);
        setSelectedFileContent(null);
        setSelectedFileLanguage(null);
        setSelectedFileSize(null);
        setSelectedFileTooLarge(false);
        setSelectedFileTruncated(false);
    }, []);

    // Expand the Files tree to a workspace-relative directory (see contextDef).
    const revealPath = useCallback(
        (relPath: string) => {
            setIsOpen(true);
            setActiveTab('files');
            setExplorerCollapsed(false);
            setRevealPathRequest(prev => ({ path: relPath, nonce: (prev?.nonce ?? 0) + 1 }));
        },
        [setIsOpen, setActiveTab, setExplorerCollapsed]
    );

    // Reopen the resumed thread's file once selectFile is bound to its workspace,
    // and show it in the tree (without forcing the Files tab the way revealPath does).
    useEffect(() => {
        if (!pendingResumeFile || !workspaceId || pendingResumeFile.workspaceId !== workspaceId) return;
        setPendingResumeFile(null);
        void selectFile(pendingResumeFile.path);
        setRevealPathRequest(prev => ({ path: pendingResumeFile.path, nonce: (prev?.nonce ?? 0) + 1 }));
    }, [pendingResumeFile, workspaceId, selectFile]);

    // Re-load the currently selected file, bypassing the large-file preview limit.
    const loadSelectedFileAnyway = useCallback(() => {
        if (!selectedFilePath) return;
        selectFile(selectedFilePath, { maxBytes: LARGE_FILE_PREVIEW_MAX_BYTES });
    }, [selectedFilePath, selectFile]);

    // Update or add a streaming file
    const updateStreamingFile = useCallback((toolCallId: string, filePath: string, content: string, isStreaming: boolean) => {
        setStreamingFiles(prev => {
            const existingIndex = prev.findIndex(f => f.toolCallId === toolCallId);
            if (existingIndex >= 0) {
                const updated = [...prev];
                updated[existingIndex] = { toolCallId, filePath, content, isStreaming };
                return updated;
            }
            return [...prev, { toolCallId, filePath, content, isStreaming }];
        });
    }, []);

    // Remove a streaming file (when tool completes and file is written)
    const removeStreamingFile = useCallback((toolCallId: string) => {
        setStreamingFiles(prev => prev.filter(f => f.toolCallId !== toolCallId));
    }, []);

    // Clear all streaming files
    const clearStreamingFiles = useCallback(() => {
        setStreamingFiles([]);
    }, []);

    // Get HTML files for preview
    const getHtmlFiles = useCallback(async (): Promise<string[]> => {
        if (!workspaceId) return [];
        try {
            const { htmlFiles } = await workspaceApiClient.getPreviewHtmlFiles(workspaceId);
            return htmlFiles;
        } catch (error) {
            console.error('Failed to get HTML files:', error);
            return [];
        }
    }, [workspaceId]);

    // Preview server management
    const startPreview = useCallback(
        async (entryFile?: string, options?: { staticOnly?: boolean }) => {
            if (!workspaceId) return;

            console.log('[ArtifactWorkspace] startPreview called for workspace:', workspaceId, 'entryFile:', entryFile);

            // Close existing preview WebSocket if any
            if (previewWsRef.current) {
                previewWsRef.current.close();
                previewWsRef.current = null;
            }

            setPreviewServer(prev => (prev ? { ...prev, status: 'starting' } : { status: 'starting' }));

            // Connect to preview status WebSocket for real-time updates
            try {
                const wsBaseUrl = await workspaceApiClient.getWsBaseUrl();
                const wsUrl = `${wsBaseUrl}/ws/preview/${workspaceId}`;
                console.log('[ArtifactWorkspace] Connecting to preview WebSocket:', wsUrl);

                const previewWs = new WebSocket(wsUrl);

                // Wait for WebSocket to open before starting preview
                await new Promise<void>((resolve, reject) => {
                    const timeout = setTimeout(() => {
                        reject(new Error('WebSocket connection timeout'));
                    }, 5000);

                    previewWs.onopen = () => {
                        clearTimeout(timeout);
                        console.log('[ArtifactWorkspace] Preview WebSocket connected');
                        resolve();
                    };

                    previewWs.onerror = error => {
                        clearTimeout(timeout);
                        console.error('[ArtifactWorkspace] Preview WebSocket error:', error);
                        reject(new Error('WebSocket connection failed'));
                    };
                });

                previewWs.onmessage = event => {
                    try {
                        const data = JSON.parse(event.data);
                        if (data.type === 'preview_status') {
                            console.log('[ArtifactWorkspace] Preview status update:', data.status);
                            setPreviewServer({
                                port: data.port,
                                url: data.url,
                                status: data.status,
                                projectType: data.projectType,
                                lastError: data.lastError,
                                logOutput: data.logOutput,
                            });
                        }
                    } catch (e) {
                        console.error('[ArtifactWorkspace] Failed to parse preview WebSocket message:', e);
                    }
                };

                previewWs.onerror = error => {
                    console.error('[ArtifactWorkspace] Preview WebSocket error:', error);
                };

                previewWs.onclose = () => {
                    console.log('[ArtifactWorkspace] Preview WebSocket closed');
                };

                previewWsRef.current = previewWs;

                // Start the preview server (this triggers the status updates via WebSocket)
                await workspaceApiClient.startPreview(workspaceId, entryFile, options);
            } catch (error: unknown) {
                console.error('Failed to start preview server:', error);
                const errorMessage = error instanceof Error ? error.message : 'Failed to start server';
                setPreviewServer(prev => (prev ? { ...prev, status: 'error', lastError: errorMessage } : { status: 'error', lastError: errorMessage }));
            }
        },
        [workspaceId]
    );

    const stopPreview = useCallback(async () => {
        if (!workspaceId) return;

        console.log('[ArtifactWorkspace] stopPreview called from callback');

        // Close preview WebSocket
        if (previewWsRef.current) {
            previewWsRef.current.close();
            previewWsRef.current = null;
        }

        try {
            await workspaceApiClient.stopPreview(workspaceId);
            setPreviewServer(prev => (prev ? { ...prev, status: 'stopped', logOutput: undefined } : null));
        } catch (error) {
            console.error('Failed to stop preview server:', error);
        }
    }, [workspaceId]);

    // Terminal management (multi-tab support)
    const createTerminal = useCallback(async (): Promise<string | null> => {
        if (!workspaceId) return null;

        try {
            const newCounter = terminalCounterRef.current + 1;
            const name = `Terminal ${newCounter}`;
            const data = await workspaceApiClient.createTerminal(workspaceId, currentThreadId, name);
            terminalCounterRef.current = newCounter;
            const newSession: TerminalSession = {
                id: data.sessionId,
                name,
                createdAt: new Date().toISOString(),
            };
            setTerminalSessions(prev => [...prev, newSession]);
            setActiveTerminalId(data.sessionId);
            return data.sessionId;
        } catch (error) {
            console.error('Failed to create terminal:', error);
            return null;
        }
    }, [workspaceId, currentThreadId]);

    const killTerminal = useCallback(
        async (sessionId: string) => {
            try {
                await workspaceApiClient.killTerminal(sessionId);
                setTerminalSessions(prev => prev.filter(s => s.id !== sessionId));
                // If we killed the active terminal, switch to another one or null
                setActiveTerminalId(prev => {
                    if (prev === sessionId) {
                        // Find another terminal to activate
                        const remaining = terminalSessions.filter(s => s.id !== sessionId);
                        return remaining.length > 0 ? remaining[remaining.length - 1].id : null;
                    }
                    return prev;
                });
            } catch (error) {
                console.error('Failed to kill terminal:', error);
            }
        },
        [terminalSessions]
    );

    const setActiveTerminal = useCallback((sessionId: string | null) => {
        setActiveTerminalId(sessionId);
    }, []);

    // Surface honesty: when a terminal is created for THIS thread (typically by
    // the agent via `alma terminal create`), make it visible — adopt the session
    // and switch the dock to the Terminal tab. An SSH session that exists only
    // as a CLI receipt, with nothing on screen, reads as a false claim.
    useEffect(() => {
        const unsubscribe = chatApiClient.addThreadListener(message => {
            if (message.type !== 'terminal_created') return;
            const data = message.data as { threadId?: string; sessionId?: string; name?: string | null } | undefined;
            if (!data?.sessionId || !data.threadId || data.threadId !== currentThreadId) return;
            const sessionId = data.sessionId;
            setTerminalSessions(prev =>
                prev.some(s => s.id === sessionId)
                    ? prev
                    : [...prev, { id: sessionId, name: data.name || `Terminal ${prev.length + 1}`, createdAt: new Date().toISOString() }]
            );
            setActiveTerminalId(sessionId);
            setActiveTab('terminal');
            setIsOpen(true);
        });
        return unsubscribe;
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [currentThreadId]);

    // A session that ended elsewhere (shell exit, `alma terminal kill`, a
    // phone closing it) leaves the dock too.
    useEffect(() => {
        const unsubscribe = chatApiClient.addThreadListener(message => {
            if (message.type !== 'terminal_closed') return;
            const data = message.data as { threadId?: string; sessionId?: string } | undefined;
            if (!data?.sessionId || data.threadId !== currentThreadId) return;
            const sessionId = data.sessionId;
            setTerminalSessions(prev => {
                if (!prev.some(s => s.id === sessionId)) return prev;
                const remaining = prev.filter(s => s.id !== sessionId);
                setActiveTerminalId(cur => (cur === sessionId ? (remaining.length > 0 ? remaining[remaining.length - 1].id : null) : cur));
                return remaining;
            });
        });
        return unsubscribe;
    }, [currentThreadId]);

    // Load terminal sessions for a given thread (or clear if no thread)
    const loadTerminalSessionsForThread = useCallback(
        async (threadId: string | null) => {
            const shouldPersist = settings?.terminal?.persistTerminals ?? true;
            if (!shouldPersist || !threadId) {
                setTerminalSessions([]);
                setActiveTerminalId(null);
                terminalCounterRef.current = 0;
                return;
            }
            try {
                const { sessions } = await workspaceApiClient.getTerminalSessions({ threadId });
                if (sessions.length > 0) {
                    const restored: TerminalSession[] = sessions.map((s, i) => ({
                        id: s.id,
                        name: s.name || `Terminal ${i + 1}`,
                        createdAt: s.createdAt,
                    }));
                    setTerminalSessions(restored);
                    setActiveTerminalId(restored[0].id);
                    terminalCounterRef.current = restored.length;
                } else {
                    setTerminalSessions([]);
                    setActiveTerminalId(null);
                    terminalCounterRef.current = 0;
                }
            } catch (error) {
                console.error('[ArtifactWorkspace] Failed to restore terminal sessions:', error);
                setTerminalSessions([]);
                setActiveTerminalId(null);
                terminalCounterRef.current = 0;
            }
        },
        [settings?.terminal?.persistTerminals]
    );

    // Initialize workspace
    const initWorkspace = useCallback(
        async (newWorkspaceId: string, newWorkspacePath: string, enableArtifacts: boolean, initialShowHiddenFiles?: boolean, threadId?: string) => {
            const newThreadId = threadId ?? null;

            // A full init is already running. Don't drop this request — park the LATEST one
            // so it's honored when the in-flight init finishes (see the drain block below).
            // Dropping it left the context stuck on the previous thread's workspace, so the
            // Artifact Sidebar refused to open until a full page reload.
            if (globalInitializing) {
                globalPendingInit = { newWorkspaceId, newWorkspacePath, enableArtifacts, initialShowHiddenFiles, newThreadId };
                console.log('[ArtifactWorkspace] Init in progress — parking latest request for', newWorkspaceId, 'thread', newThreadId);
                return;
            }

            // If already initialized with the same workspace AND same thread, just refresh.
            // The guard checks the module globals (which persist across renders), but React
            // state can lag or diverge from them; re-assert it idempotently so this fast path
            // can never LEAVE the context bound to null/stale values (which would keep the
            // Artifact Sidebar shut). setState to an equal value is a no-op, so this is free
            // in the common case and self-healing in the divergent one.
            if (globalInitializedWorkspaceId === newWorkspaceId && globalInitializedThreadId === newThreadId) {
                console.log('[ArtifactWorkspace] Same workspace and thread, refreshing file tree:', newWorkspaceId);
                setWorkspaceId(newWorkspaceId);
                setWorkspacePath(newWorkspacePath);
                setCurrentThreadId(newThreadId);
                refreshFileTree();
                return;
            }

            // Same workspace but thread changed: swap thread-scoped state (terminal sessions
            // are per-thread; workspace-level state can stay). Re-assert the workspace React
            // state here too (same idempotent-sync reasoning as above).
            if (globalInitializedWorkspaceId === newWorkspaceId) {
                console.log('[ArtifactWorkspace] Same workspace, switching thread:', globalInitializedThreadId, '->', newThreadId);
                globalInitializedThreadId = newThreadId;
                setWorkspaceId(newWorkspaceId);
                setWorkspacePath(newWorkspacePath);
                setCurrentThreadId(newThreadId);
                await loadTerminalSessionsForThread(newThreadId);
                refreshFileTree();
                return;
            }

            // Set flags immediately to prevent concurrent calls
            globalInitializing = true;
            const previousWorkspaceId = globalInitializedWorkspaceId;
            globalInitializedWorkspaceId = newWorkspaceId;
            globalInitializedThreadId = newThreadId;
            console.log('[ArtifactWorkspace] Initializing workspace:', newWorkspaceId, '(previous:', previousWorkspaceId, ') thread:', newThreadId);

            // Everything below runs under the globalInitializing lock. The try/finally
            // guarantees the lock is released even if an await throws (e.g. getWsBaseUrl
            // rejecting while the backend is busy) — otherwise the lock wedges and every
            // future init is dropped by the guard above until a page reload.
            try {
                // Clean up previous workspace connection
                if (wsRef.current) {
                    wsRef.current.close();
                    wsRef.current = null;
                }

                setWorkspaceId(newWorkspaceId);
                setWorkspacePath(newWorkspacePath);
                setIsArtifactModeEnabled(enableArtifacts);
                const initialHidden = initialShowHiddenFiles ?? false;
                setShowHiddenFilesState(initialHidden);
                showHiddenFilesRef.current = initialHidden;
                setCurrentThreadId(newThreadId);
                setFileTree([]);
                setSelectedFilePath(null);
                setSelectedFileRevision(0);
                setPresentationProgress(null);
                setSelectedFileContent(null);
                setSelectedFileLanguage(null);
                setSelectedFileSize(null);
                setSelectedFileTooLarge(false);
                setSelectedFileTruncated(false);
                setStreamingFiles([]);
                setPreviewServer(null);

                // Restore persisted terminal sessions for this thread, or start fresh
                await loadTerminalSessionsForThread(newThreadId);

                // Connect WebSocket for any workspace (artifact mode or regular)
                if (newWorkspaceId) {
                    // Get dynamic WebSocket URL
                    const wsBaseUrl = await workspaceApiClient.getWsBaseUrl();
                    const wsUrl = `${wsBaseUrl}/ws/workspace/${newWorkspaceId}`;
                    console.log('[ArtifactWorkspace] Connecting to WebSocket:', wsUrl);
                    const ws = new WebSocket(wsUrl);

                    ws.onopen = () => {
                        console.log('[ArtifactWorkspace] WebSocket connected for', newWorkspaceId);
                        // Send initial showHiddenFiles setting
                        if (initialShowHiddenFiles) {
                            ws.send(JSON.stringify({ type: 'set_show_hidden_files', showHiddenFiles: true }));
                        }
                    };

                    ws.onmessage = event => {
                        const data = JSON.parse(event.data);
                        console.log('[ArtifactWorkspace] WebSocket message:', data.type, 'for workspace:', newWorkspaceId);

                        // Verify this message is for the current workspace
                        if (globalInitializedWorkspaceId !== newWorkspaceId) {
                            console.log('[ArtifactWorkspace] WebSocket message discarded - workspace changed');
                            return;
                        }

                        if (data.type === 'file_tree_sync') {
                            // The server's tree is newer than any HTTP listing still in flight.
                            fileTreeRequestSeqRef.current++;
                            setIsLoadingFiles(false);
                            setFileTree(data.files);
                        } else if (data.type === 'file_change') {
                            // Refresh the tree once per burst: a move is an unlink plus an add
                            // (plus folder events), each its own message.
                            if (fileTreeRefreshTimerRef.current) clearTimeout(fileTreeRefreshTimerRef.current);
                            fileTreeRefreshTimerRef.current = setTimeout(() => {
                                fileTreeRefreshTimerRef.current = null;
                                if (globalInitializedWorkspaceId === newWorkspaceId) refreshFileTree(newWorkspaceId);
                            }, 150);
                            // The watcher reports native separators; tree and selection use '/'.
                            const changedPath = typeof data.path === 'string' ? data.path.replace(/\\/g, '/') : '';
                            const selected = currentFileRequestRef.current;
                            // Fetch the selected file again: a 404 is the only proof it is gone.
                            const reloadSelected = (filePath: string) => {
                                workspaceApiClient
                                    .getWorkspaceFileContent(newWorkspaceId, filePath)
                                    .then(fileData => {
                                        // Only update if still the same file is selected
                                        if (currentFileRequestRef.current === filePath) {
                                            setSelectedFileMissing(false);
                                            setSelectedFileContent(fileData.content);
                                            setSelectedFileLanguage(fileData.language);
                                            setSelectedFileSize(fileData.size ?? null);
                                            setSelectedFileTooLarge(fileData.tooLarge ?? false);
                                            setSelectedFileTruncated(fileData.truncated ?? false);
                                        }
                                    })
                                    .catch(error => {
                                        if (currentFileRequestRef.current !== filePath) return;
                                        if ((error as { status?: number } | null)?.status === 404) {
                                            setSelectedFileMissing(true);
                                            setSelectedFileContent(null);
                                            setIsLoadingFileContent(false);
                                            return;
                                        }
                                        console.error('[ArtifactWorkspace] Failed to reload file content:', error);
                                    });
                            };
                            if (
                                changedPath &&
                                selected &&
                                (data.eventType === 'unlink' || data.eventType === 'unlinkDir') &&
                                (selected === changedPath || selected.startsWith(`${changedPath}/`))
                            ) {
                                // An unlink is not proof the file is gone: an atomic save (a temp
                                // file renamed over it, or an editor's "safe write") can report one
                                // for a path that is back a moment later (Discord: WSFcloud). Ask
                                // again after the save has landed.
                                setTimeout(() => {
                                    if (globalInitializedWorkspaceId === newWorkspaceId && currentFileRequestRef.current === selected) {
                                        reloadSelected(selected);
                                    }
                                }, 400);
                            } else if (changedPath && selected === changedPath) {
                                // Reload file content: the selected file changed (or came back)
                                setSelectedFileRevision(revision => revision + 1);
                                reloadSelected(changedPath);
                            }
                        } else if (data.type === 'error') {
                            console.error('[ArtifactWorkspace] WebSocket server error:', data.error);
                        }
                    };

                    ws.onerror = error => {
                        console.error('[ArtifactWorkspace] WebSocket connection error:', error);
                    };

                    ws.onclose = event => {
                        console.log('[ArtifactWorkspace] WebSocket closed:', event.code, event.reason);
                    };

                    wsRef.current = ws;

                    // Restore the workspace's tab, and reopen the dock only for a thread the
                    // person pinned it to. Never auto-open otherwise — opening the sidebar is
                    // always a user action. Restore can only OPEN, never close: the sidebar's
                    // self-serve bind path opens the shell first and binds after, so closing
                    // here would slam shut a sidebar the user just explicitly opened (the
                    // click must always win). The thread switch itself already closed the
                    // dock (ChatLayout runs cleanup() before this init).
                    const savedState = getSidebarState(newWorkspaceId);
                    if (savedState?.activeTab) {
                        setActiveTabState(savedState.activeTab);
                    }
                    if (newThreadId && readPinnedThreads().includes(newThreadId)) {
                        setIsOpenState(true);
                    }
                    // First visit to this thread since launch, with a dock left open
                    // there last time: bring back the tab, the file and the pages.
                    // Also only ever OPENS (see above).
                    const resume = newThreadId ? getDockSessionStore().takeForResume(newThreadId) : null;
                    if (resume && resume.workspaceId === newWorkspaceId) {
                        setIsOpenState(true);
                        setActiveTabState(resume.activeTab);
                        const seeded = restoreBrowserTabs(resume, makeTabId);
                        if (seeded) {
                            setBrowserTabs(prev => (prev[newWorkspaceId] ? prev : { ...prev, [newWorkspaceId]: seeded }));
                        }
                        setPendingResumeFile(resume.selectedFilePath ? { workspaceId: newWorkspaceId, path: resume.selectedFilePath } : null);
                    }

                    // Fetch initial file tree via HTTP as a backup
                    // (WebSocket should send file_tree_sync, but this ensures we have data)
                    setTimeout(() => {
                        // Verify workspace hasn't changed before fetching
                        if (globalInitializedWorkspaceId === newWorkspaceId) {
                            refreshFileTree(newWorkspaceId);
                        }
                    }, 500);
                }
            } catch (error) {
                // Swallow init failures (e.g. a transient getWsBaseUrl/network hiccup while the
                // backend is busy): log, release the lock in finally, and still drain any parked
                // request below. If this rejected instead, the throw would skip the drain and
                // strand the parked target. The stale artifact-workspace 404 recovery lives in
                // ChatLayout around getWorkspace, so nothing downstream needs this to reject.
                console.error('[ArtifactWorkspace] Workspace initialization failed:', error);
            } finally {
                // Always release the lock, even after a throw. Leaving it set wedges every
                // future init behind the guard at the top until a full page reload.
                globalInitializing = false;
            }

            // Honor any target requested while we were initializing (parked in
            // globalPendingInit above) so the context can never stay bound to the previous
            // thread's workspace — the state that made the Artifact Sidebar refuse to open.
            if (globalPendingInit) {
                const pending = globalPendingInit;
                globalPendingInit = null;
                if (pending.newWorkspaceId !== newWorkspaceId || pending.newThreadId !== newThreadId) {
                    await initWorkspaceRef.current?.(
                        pending.newWorkspaceId,
                        pending.newWorkspacePath,
                        pending.enableArtifacts,
                        pending.initialShowHiddenFiles,
                        pending.newThreadId ?? undefined
                    );
                }
            }
        },
        [refreshFileTree, loadTerminalSessionsForThread, setBrowserTabs]
    );

    // Keep the ref pointing at the latest initWorkspace so the drain step above can
    // re-enter it without adding initWorkspace to its own dependency list.
    useEffect(() => {
        initWorkspaceRef.current = initWorkspace;
    }, [initWorkspace]);

    // Cleanup
    const cleanup = useCallback(() => {
        if (wsRef.current) {
            wsRef.current.close();
            wsRef.current = null;
        }

        // Close preview WebSocket if open
        if (previewWsRef.current) {
            previewWsRef.current.close();
            previewWsRef.current = null;
        }

        // Reset global state only when explicitly cleaning up (not on StrictMode remount)
        // This allows switching to a different workspace
        globalInitializedWorkspaceId = null;
        globalInitializedThreadId = null;
        globalInitializing = false;

        // Kill terminal sessions only if persistence is disabled
        const shouldPersist = settings?.terminal?.persistTerminals ?? true;
        if (!shouldPersist) {
            for (const session of terminalSessions) {
                workspaceApiClient.killTerminal(session.id).catch(() => {});
            }
        }

        // Stop preview if running
        if (workspaceId && previewServer?.status === 'running') {
            console.log('[ArtifactWorkspace] cleanup: stopping preview server');
            console.trace('[ArtifactWorkspace] cleanup stack trace');
            workspaceApiClient.stopPreview(workspaceId).catch(() => {});
        }

        setWorkspaceId(null);
        setWorkspacePath(null);
        setIsArtifactModeEnabled(false);
        setShowHiddenFilesState(false);
        showHiddenFilesRef.current = false;
        setCurrentThreadId(null);
        setFileTree([]);
        setSelectedFilePath(null);
        setSelectedFileRevision(0);
        setPresentationProgress(null);
        setSelectedFileContent(null);
        setSelectedFileLanguage(null);
        setSelectedFileSize(null);
        setSelectedFileTooLarge(false);
        setSelectedFileTruncated(false);
        setStreamingFiles([]);
        setPreviewServer(null);
        setTerminalSessions([]);
        setActiveTerminalId(null);
        terminalCounterRef.current = 0;
        setIsOpenState(false);
        setFocusModeState(false);
        setUserDismissedSidebar(false);
    }, [terminalSessions, workspaceId, previewServer?.status, settings?.terminal?.persistTerminals]);

    // Cleanup on unmount
    useEffect(() => {
        return () => {
            if (wsRef.current) {
                wsRef.current.close();
            }
        };
    }, []);

    // Publish the current file tree + open action so clickable file references in
    // message text (async-code-block's InlineCode) resolve and open against live data
    // at click time, even from a completed message whose render captured a stale/empty
    // tree and a selectFile bound to a null workspace id.
    useEffect(() => {
        publishWorkspaceFiles(
            fileTree,
            workspacePath,
            relPath => {
                setIsOpen(true);
                setActiveTab('files');
                setExplorerCollapsed(true);
                selectFile(relPath);
            },
            // A click that misses the cached tree asks for the tree as it is on
            // disk now. Hidden folders are included: an agent often writes its
            // output under one (`.scratch/…/report.html`), and a link to it must
            // open even while the explorer hides them. The fresh tree replaces the
            // cached one only when it shows what the explorer would.
            workspaceId
                ? async () => {
                      const data = await workspaceApiClient.getWorkspaceFiles(workspaceId, { showHiddenFiles: true });
                      if (globalInitializedWorkspaceId === workspaceId && showHiddenFilesRef.current) setFileTree(data.files);
                      return data.files;
                  }
                : null
        );
    }, [fileTree, workspacePath, workspaceId, setIsOpen, setActiveTab, setExplorerCollapsed, selectFile]);

    // Publish the "open the Preview panel" action so a localhost preview URL in message
    // text (rendered as a PreviewLinkChip) can open the sidebar's Preview tab and boot
    // the workspace preview server on click — resolving against live state, not the
    // (possibly stale) context a completed message captured when it rendered.
    useEffect(() => {
        publishPreviewOpener(() => {
            setIsOpen(true);
            setActiveTab('preview');
            const status = previewServerRef.current?.status;
            // One-click: if nothing is already serving, boot the managed preview.
            if (status !== 'running' && status !== 'starting' && status !== 'installing') {
                void startPreview();
            }
        });
    }, [setIsOpen, setActiveTab, startPreview]);

    return (
        <ArtifactWorkspaceContext.Provider
            value={{
                workspaceId,
                workspacePath,
                isArtifactModeEnabled,
                threadId: currentThreadId,
                isOpen,
                setIsOpen,
                pinnedThreadIds,
                setSidebarPinned,
                userDismissedSidebar,
                width,
                setWidth,
                // Reported as OFF whenever the dock is closed: consumers lay
                // themselves out from this, and a stale true is what made the
                // composer float over a chat with no preview.
                isFocusMode: isFocusMode && isOpen,
                setFocusMode,
                isResizing,
                setIsResizing: handleSetIsResizing,
                resetWidth,
                activeTab,
                setActiveTab,
                fileTree,
                isLoadingFiles,
                selectedFilePath,
                selectedFileRevision,
                presentationProgress,
                setPresentationProgress,
                isExternalFile,
                selectedFileMissing,
                explorerCollapsed,
                setExplorerCollapsed,
                selectFile,
                closeFile,
                revealPath,
                revealPathRequest,
                refreshFileTree,
                showHiddenFiles,
                setShowHiddenFiles,
                selectedFileContent,
                selectedFileLanguage,
                isLoadingFileContent,
                selectedFileSize,
                selectedFileTooLarge,
                selectedFileTruncated,
                loadSelectedFileAnyway,
                streamingFiles,
                updateStreamingFile,
                removeStreamingFile,
                clearStreamingFiles,
                previewServer,
                getHtmlFiles,
                startPreview,
                stopPreview,
                terminalSessions,
                activeTerminalId,
                createTerminal,
                killTerminal,
                setActiveTerminal,
                initWorkspace,
                cleanup,
                sendMessage,
                setSendMessage,
                isGenerating,
                setIsGenerating,
            }}
        >
            {children}
        </ArtifactWorkspaceContext.Provider>
    );
}
