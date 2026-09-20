import { ReactNode, useState, useCallback, useEffect, useRef } from 'react';
import { useSettings } from '@/hooks';
import { ArtifactPanelContext } from './artifactPanelContextDef';
import type { Artifact, ArtifactViewMode } from '@/types/artifact';
import { ARTIFACT_PANEL_DEFAULTS } from '@/types/artifact';
import { onLayoutReset } from '@/lib/layoutReset';

export function ArtifactPanelProvider({ children }: { children: ReactNode }) {
    const { settings, updateSettings } = useSettings();
    const [isOpen, setIsOpenState] = useState(false);
    const [width, setWidthState] = useState<number>(settings?.ui?.artifactPanelWidth || ARTIFACT_PANEL_DEFAULTS.defaultWidth);
    const [isResizing, setIsResizing] = useState(false);
    const [activeArtifactId, setActiveArtifactId] = useState<string | null>(null);
    const [viewMode, setViewMode] = useState<ArtifactViewMode>('preview');
    const [artifacts, setArtifacts] = useState<Artifact[]>([]);
    const [userDismissed, setUserDismissed] = useState(false);
    const widthRef = useRef(width);
    const lastWidthChangeTime = useRef<number>(0);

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
        // Track when user explicitly closes the panel so auto-open won't override their choice
        if (!open) {
            setUserDismissed(true);
        }
    }, []);

    const setWidth = useCallback((newWidth: number) => {
        const constrainedWidth = Math.max(ARTIFACT_PANEL_DEFAULTS.minWidth, newWidth);
        widthRef.current = constrainedWidth;
        lastWidthChangeTime.current = Date.now(); // Mark time of local change
        setWidthState(constrainedWidth);
    }, []);

    // Divider double-click: default width, persisted right away. Stamps the
    // local-change time so the settings→state sync above does not snap the
    // panel back to the dragged width while the save is in flight.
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
    // follow it locally so the panel moves in the same frame as the sidebar.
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
        setUserDismissed(false);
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
                resetWidth,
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
                userDismissed,
            }}
        >
            {children}
        </ArtifactPanelContext.Provider>
    );
}
