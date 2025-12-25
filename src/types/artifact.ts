/**
 * Artifact types supported by the preview panel
 */
export type ArtifactType = 'code' | 'html' | 'react' | 'markdown' | 'mermaid' | 'svg' | 'script';

/**
 * Represents a single artifact extracted from AI response
 */
export interface Artifact {
    id: string;
    type: ArtifactType;
    title: string;
    language?: string;
    content: string;
    messageId: string;
    /** Whether this artifact is still being streamed (incomplete) */
    isStreaming?: boolean;
}

/**
 * View mode for artifact display
 */
export type ArtifactViewMode = 'preview' | 'code';

/**
 * Artifact panel state
 */
export interface ArtifactPanelState {
    isOpen: boolean;
    width: number;
    activeArtifactId: string | null;
    viewMode: ArtifactViewMode;
}

/**
 * Default artifact panel settings
 */
export const ARTIFACT_PANEL_DEFAULTS = {
    minWidth: 300,
    maxWidth: 1200,
    defaultWidth: 420,
} as const;
