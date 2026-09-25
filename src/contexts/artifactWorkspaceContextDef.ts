import { createContext } from 'react';
import type { FileTreeNode, PreviewServerInfo } from '@/services/workspaceApiClient';
import type { PresentationToolProgress } from '@/lib/presentationToolProgress';

export type { FileTreeNode, PreviewServerInfo };
export type ArtifactSidebarTab = 'files' | 'diff' | 'commit' | 'terminal' | 'preview' | 'tools' | 'mentions';

// Represents a file being written by the Write tool during streaming
export interface StreamingFile {
    toolCallId: string;
    filePath: string;
    content: string;
    isStreaming: boolean; // true while input is still streaming
}

// Represents a terminal session
export interface TerminalSession {
    id: string;
    name: string;
    createdAt: string;
}

export interface ArtifactWorkspaceContextValue {
    /**
     * Focus mode: the preview takes the whole content area and the composer
     * floats over its bottom edge. It lives HERE, with the dock's own isOpen
     * and width — putting it in the artifact PANEL context meant any workspace
     * state change (starting a dev server, for one) re-rendered the dock from
     * a width that knew nothing about focus, and the preview silently dropped
     * out of fullscreen.
     */
    isFocusMode: boolean;
    setFocusMode: (focus: boolean) => void;
    // Workspace
    workspaceId: string | null;
    workspacePath: string | null;
    isArtifactModeEnabled: boolean;
    threadId: string | null;

    // Sidebar state
    isOpen: boolean;
    setIsOpen: (open: boolean) => void;
    /**
     * Threads the dock is pinned to. Switching threads closes the dock; a
     * pinned thread comes back with it open. Persisted per app, not per
     * workspace, so a project's threads no longer share one open dock.
     */
    pinnedThreadIds: string[];
    setSidebarPinned: (threadId: string, pinned: boolean) => void;
    /** True if the user manually closed the sidebar in this thread session */
    userDismissedSidebar: boolean;
    width: number;
    setWidth: (width: number) => void;
    isResizing: boolean;
    setIsResizing: (isResizing: boolean) => void;
    /** Put the dock back to its default width and persist it (divider double-click). */
    resetWidth: () => void;
    activeTab: ArtifactSidebarTab;
    setActiveTab: (tab: ArtifactSidebarTab) => void;

    // File tree
    fileTree: FileTreeNode[];
    isLoadingFiles: boolean;
    selectedFilePath: string | null;
    /** Increments whenever the selected file is reselected or changes on disk. Binary previews use it to reload the same path. */
    selectedFileRevision: number;
    /** Latest structured slide checkpoint emitted by the active thread. */
    presentationProgress: PresentationToolProgress | null;
    setPresentationProgress: (progress: PresentationToolProgress | null) => void;
    /** True when the selected file is an absolute path outside the workspace (previewed via the absolute-path endpoints). */
    isExternalFile: boolean;
    /** True when the selected file is no longer on disk (moved or deleted since it was listed or opened). */
    selectedFileMissing: boolean;
    /** Whether the in-tab file Explorer is collapsed (so the preview uses the full width). */
    explorerCollapsed: boolean;
    setExplorerCollapsed: (collapsed: boolean) => void;
    selectFile: (path: string, options?: { maxBytes?: number }) => void;
    /** Drop the selected file so the Files tab shows the empty preview again. */
    closeFile: () => void;
    /**
     * Open the sidebar's Files tab with the explorer visible and the tree
     * expanded down to (and including) this WORKSPACE-RELATIVE directory.
     * (Clicking a directory resource card used to open the tab without
     * expanding anything — the tree looked untouched.)
     */
    revealPath: (relPath: string) => void;
    /** One-shot reveal request consumed by the FileExplorer (nonce re-triggers repeats). */
    revealPathRequest: { path: string; nonce: number } | null;
    refreshFileTree: (targetWorkspaceId?: string) => Promise<void>;
    showHiddenFiles: boolean;
    setShowHiddenFiles: (show: boolean) => void;

    // File content
    selectedFileContent: string | null;
    selectedFileLanguage: string | null;
    isLoadingFileContent: boolean;
    /** Byte size of the selected file (from the large-file guard), or null if unknown. */
    selectedFileSize: number | null;
    /** True when the selected file is over the preview limit and its content was withheld. */
    selectedFileTooLarge: boolean;
    /** True when only the leading slice of the selected file was read. */
    selectedFileTruncated: boolean;
    /** Re-load the selected file, bypassing the large-file preview limit. */
    loadSelectedFileAnyway: () => void;

    // Streaming files (files being written by Write tool)
    streamingFiles: StreamingFile[];
    updateStreamingFile: (toolCallId: string, filePath: string, content: string, isStreaming: boolean) => void;
    removeStreamingFile: (toolCallId: string) => void;
    clearStreamingFiles: () => void;

    // Preview server
    previewServer: PreviewServerInfo | null;
    getHtmlFiles: () => Promise<string[]>;
    /** staticOnly: serve entryFile with the built-in static server even in a dev-server project. */
    startPreview: (entryFile?: string, options?: { staticOnly?: boolean }) => Promise<void>;
    stopPreview: () => Promise<void>;

    // Terminal (multi-tab support)
    terminalSessions: TerminalSession[];
    activeTerminalId: string | null;
    /** Creates a terminal in the bound workspace; resolves to the sessionId (null when no workspace / on failure). */
    createTerminal: () => Promise<string | null>;
    killTerminal: (sessionId: string) => Promise<void>;
    setActiveTerminal: (sessionId: string | null) => void;

    // Initialize/cleanup
    initWorkspace: (workspaceId: string, workspacePath: string, enableArtifacts: boolean, initialShowHiddenFiles?: boolean, threadId?: string) => Promise<void>;
    cleanup: () => void;

    // Message sending (for child components to send messages to chat)
    sendMessage: ((message: string) => void) | null;
    setSendMessage: (fn: ((message: string) => void) | null) => void;

    // Generation state (for showing loading states in child components)
    isGenerating: boolean;
    setIsGenerating: (isGenerating: boolean) => void;
}

export const ArtifactWorkspaceContext = createContext<ArtifactWorkspaceContextValue | null>(null);
