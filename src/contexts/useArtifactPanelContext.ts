import { useContext } from 'react';
import { ArtifactPanelContext } from './artifactPanelContextDef';

export function useArtifactPanelContext() {
    const context = useContext(ArtifactPanelContext);
    if (!context) {
        throw new Error('useArtifactPanelContext must be used within an ArtifactPanelProvider');
    }
    return context;
}
