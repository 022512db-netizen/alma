import { createContext } from 'react';
import type { FileTreeNode, PreviewServerInfo } from '@/services/workspaceApiClient';

export type { FileTreeNode, PreviewServerInfo };
export type ArtifactSidebarTab = 'files' | 'terminal' | 'preview';

export interface ArtifactWorkspaceContextValue {
    // Workspace
    workspaceId: string | null;
    workspacePath: string | null;
    isArtifactModeEnabled: boolean;

    // Sidebar state
    isOpen: boolean;
    setIsOpen: (open: boolean) => void;
    width: number;
    setWidth: (width: number) => void;
    isResizing: boolean;
    setIsResizing: (isResizing: boolean) => void;
    activeTab: ArtifactSidebarTab;
    setActiveTab: (tab: ArtifactSidebarTab) => void;

    // File tree
    fileTree: FileTreeNode[];
    isLoadingFiles: boolean;
    selectedFilePath: string | null;
    selectFile: (path: string) => void;
    refreshFileTree: () => Promise<void>;

    // File content
    selectedFileContent: string | null;
    selectedFileLanguage: string | null;
    isLoadingFileContent: boolean;

    // Preview server
    previewServer: PreviewServerInfo | null;
    startPreview: () => Promise<void>;
    stopPreview: () => Promise<void>;

    // Terminal
    terminalSessionId: string | null;
    createTerminal: () => Promise<void>;
    killTerminal: () => Promise<void>;

    // Initialize/cleanup
    initWorkspace: (workspaceId: string, workspacePath: string, enableArtifacts: boolean) => Promise<void>;
    cleanup: () => void;
}

export const ArtifactWorkspaceContext = createContext<ArtifactWorkspaceContextValue | null>(null);
