import { useContext } from 'react';
import { ArtifactWorkspaceContext, type ArtifactWorkspaceContextValue } from './artifactWorkspaceContextDef';

export function useArtifactWorkspaceContext(): ArtifactWorkspaceContextValue {
    const context = useContext(ArtifactWorkspaceContext);
    if (!context) {
        throw new Error('useArtifactWorkspaceContext must be used within an ArtifactWorkspaceProvider');
    }
    return context;
}
