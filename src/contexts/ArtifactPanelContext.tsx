import { ReactNode, useState, useCallback, useEffect } from 'react';
import { useSettings } from '@/hooks';
import { ArtifactPanelContext } from './artifactPanelContextDef';
import type { Artifact, ArtifactViewMode } from '@/types/artifact';
import { ARTIFACT_PANEL_DEFAULTS } from '@/types/artifact';

export function ArtifactPanelProvider({ children }: { children: ReactNode }) {
    const { settings, updateSettings } = useSettings();
    const [isOpen, setIsOpenState] = useState(false);
    const [width, setWidthState] = useState<number>(settings?.ui?.artifactPanelWidth || ARTIFACT_PANEL_DEFAULTS.defaultWidth);
    const [isResizing, setIsResizing] = useState(false);
    const [activeArtifactId, setActiveArtifactId] = useState<string | null>(null);
    const [viewMode, setViewMode] = useState<ArtifactViewMode>('preview');
    const [artifacts, setArtifacts] = useState<Artifact[]>([]);

    // Sync width from settings
    useEffect(() => {
        if (settings?.ui?.artifactPanelWidth) {
            setWidthState(settings.ui.artifactPanelWidth);
        }
    }, [settings?.ui?.artifactPanelWidth]);

    const setIsOpen = useCallback((open: boolean) => {
        setIsOpenState(open);
        // If closing, don't clear artifacts - keep them for reopening
    }, []);

    const setWidth = useCallback((newWidth: number) => {
        const constrainedWidth = Math.max(ARTIFACT_PANEL_DEFAULTS.minWidth, Math.min(ARTIFACT_PANEL_DEFAULTS.maxWidth, newWidth));
        setWidthState(constrainedWidth);
    }, []);

    const handleSetIsResizing = useCallback(
        (resizing: boolean) => {
            setIsResizing(resizing);
            // Save width to settings when resizing ends
            if (!resizing && settings && width !== settings.ui?.artifactPanelWidth) {
                updateSettings({
                    ui: {
                        ...settings.ui,
                        artifactPanelWidth: width,
                    },
                });
            }
        },
        [settings, width, updateSettings]
    );

    const addArtifact = useCallback((artifact: Artifact) => {
        setArtifacts(prev => {
            // Check if artifact already exists
            const exists = prev.some(a => a.id === artifact.id);
            if (exists) {
                return prev.map(a => (a.id === artifact.id ? artifact : a));
            }
            return [...prev, artifact];
        });
    }, []);

    const addArtifacts = useCallback((newArtifacts: Artifact[]) => {
        setArtifacts(prev => {
            const merged = [...prev];
            for (const artifact of newArtifacts) {
                const existingIndex = merged.findIndex(a => a.id === artifact.id);
                if (existingIndex >= 0) {
                    merged[existingIndex] = artifact;
                } else {
                    merged.push(artifact);
                }
            }
            return merged;
        });
    }, []);

    const removeArtifact = useCallback((id: string) => {
        setArtifacts(prev => prev.filter(a => a.id !== id));
        setActiveArtifactId(prevActive => (prevActive === id ? null : prevActive));
    }, []);

    const clearArtifacts = useCallback(() => {
        setArtifacts([]);
        setActiveArtifactId(null);
        setIsOpenState(false);
    }, []);

    const openArtifact = useCallback((artifact: Artifact) => {
        setArtifacts(prev => {
            const exists = prev.some(a => a.id === artifact.id);
            if (exists) {
                return prev.map(a => (a.id === artifact.id ? artifact : a));
            }
            return [...prev, artifact];
        });
        setActiveArtifactId(artifact.id);
        setIsOpenState(true);
        // Default to code view during streaming, so user can see code being generated
        setViewMode('code');
    }, []);

    return (
        <ArtifactPanelContext.Provider
            value={{
                isOpen,
                setIsOpen,
                width,
                setWidth,
                isResizing,
                setIsResizing: handleSetIsResizing,
                activeArtifactId,
                setActiveArtifactId,
                viewMode,
                setViewMode,
                artifacts,
                addArtifact,
                addArtifacts,
                removeArtifact,
                clearArtifacts,
                openArtifact,
            }}
        >
            {children}
        </ArtifactPanelContext.Provider>
    );
}
