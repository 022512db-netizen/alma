import { createContext } from 'react';
import type { Artifact, ArtifactViewMode } from '@/types/artifact';

export interface ArtifactPanelContextValue {
    /**
     * Focus mode: the preview takes the whole content area and the composer
     * floats over its bottom edge. Squeezing a page into a side panel makes
     * responsive layouts collapse and hides the very thing you are inspecting,
     * so the preview can claim the full width instead of being a column.
     */
    isFocusMode: boolean;
    setFocusMode: (focus: boolean) => void;
    isOpen: boolean;
    setIsOpen: (open: boolean) => void;
    width: number;
    setWidth: (width: number) => void;
    isResizing: boolean;
    setIsResizing: (isResizing: boolean) => void;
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
