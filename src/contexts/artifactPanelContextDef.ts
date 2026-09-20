import { createContext } from 'react';
import type { Artifact, ArtifactViewMode } from '@/types/artifact';

export interface ArtifactPanelContextValue {
    isOpen: boolean;
    setIsOpen: (open: boolean) => void;
    width: number;
    setWidth: (width: number) => void;
    isResizing: boolean;
    setIsResizing: (isResizing: boolean) => void;
    /** Put the panel back to its default width and persist it (divider double-click). */
    resetWidth: () => void;
    activeArtifactId: string | null;
    setActiveArtifactId: (id: string | null) => void;
    viewMode: ArtifactViewMode;
    setViewMode: (mode: ArtifactViewMode) => void;
    artifacts: Artifact[];
    addArtifact: (artifact: Artifact) => void;
    addArtifacts: (artifacts: Artifact[]) => void;
    removeArtifact: (id: string) => void;
    clearArtifacts: () => void;
    openArtifact: (artifact: Artifact) => void;
    /** True if the user manually closed the panel in this thread session */
    userDismissed: boolean;
}

export const ArtifactPanelContext = createContext<ArtifactPanelContextValue | null>(null);
