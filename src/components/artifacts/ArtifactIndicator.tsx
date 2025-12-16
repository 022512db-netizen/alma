import { memo, useCallback } from 'react';
import { Code2, FileCode, FileText, GitBranch, Image, ExternalLink, Terminal } from 'lucide-react';
import { cn } from '@/lib/utils';
import type { Artifact, ArtifactType } from '@/types/artifact';
import { useArtifactPanelContext } from '@/contexts/useArtifactPanelContext';

interface ArtifactIndicatorProps {
    artifact: Artifact;
    className?: string;
}

const typeIcons: Record<ArtifactType, typeof Code2> = {
    code: Code2,
    html: FileCode,
    react: FileCode,
    markdown: FileText,
    mermaid: GitBranch,
    svg: Image,
    script: Terminal,
};

const typeLabels: Record<ArtifactType, string> = {
    code: 'Code',
    html: 'HTML',
    react: 'React',
    markdown: 'Markdown',
    mermaid: 'Mermaid',
    svg: 'SVG',
    script: 'Script',
};

export const ArtifactIndicator = memo(function ArtifactIndicator({ artifact, className }: ArtifactIndicatorProps) {
    const { openArtifact } = useArtifactPanelContext();
    const Icon = typeIcons[artifact.type] || Code2;

    const handleClick = useCallback(() => {
        openArtifact(artifact);
    }, [openArtifact, artifact]);

    return (
        <button
            className={cn(
                'inline-flex items-center gap-2 px-3 py-1.5 rounded-lg',
                'bg-primary/5 hover:bg-primary/10 border border-primary/20',
                'text-sm text-primary transition-colors cursor-pointer',
                'group',
                className
            )}
            onClick={handleClick}
        >
            <Icon className="size-4 shrink-0" />
            <span className="truncate max-w-[200px]">{artifact.title}</span>
            <span className="text-xs text-muted-foreground">({typeLabels[artifact.type]})</span>
            <ExternalLink className="size-3 opacity-0 group-hover:opacity-100 transition-opacity shrink-0" />
        </button>
    );
});

interface ArtifactIndicatorListProps {
    artifacts: Artifact[];
    className?: string;
}

export function ArtifactIndicatorList({ artifacts, className }: ArtifactIndicatorListProps) {
    if (artifacts.length === 0) return null;

    return (
        <div className={cn('flex flex-wrap gap-2 mt-3', className)}>
            {artifacts.map(artifact => (
                <ArtifactIndicator key={artifact.id} artifact={artifact} />
            ))}
        </div>
    );
}
