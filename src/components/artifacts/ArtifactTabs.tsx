import { X, Code2, FileText, Image, GitBranch, FileCode, Terminal } from 'lucide-react';
import { cn } from '@/lib/utils';
import type { Artifact, ArtifactType } from '@/types/artifact';

interface ArtifactTabsProps {
    artifacts: Artifact[];
    activeId: string | null;
    onSelect: (id: string) => void;
    onClose: (id: string) => void;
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

export function ArtifactTabs({ artifacts, activeId, onSelect, onClose }: ArtifactTabsProps) {
    return (
        <div className="flex items-center gap-0.5 px-2 py-1 border-b border-border/50 overflow-x-auto scrollbar-hide">
            {artifacts.map(artifact => {
                const Icon = typeIcons[artifact.type] || Code2;
                const isActive = artifact.id === activeId;

                return (
                    <div
                        key={artifact.id}
                        className={cn(
                            'group flex items-center gap-1.5 px-2 py-1 rounded-md cursor-pointer transition-colors',
                            'hover:bg-muted/50',
                            isActive && 'bg-muted'
                        )}
                        onClick={() => onSelect(artifact.id)}
                    >
                        <Icon className="size-3 shrink-0 text-muted-foreground" />
                        <span className="text-xs truncate max-w-[100px]">{artifact.title}</span>
                        <button
                            className={cn(
                                'size-4 rounded-sm flex items-center justify-center transition-opacity',
                                'opacity-0 group-hover:opacity-100 hover:bg-muted-foreground/20',
                                isActive && 'opacity-50'
                            )}
                            onClick={e => {
                                e.stopPropagation();
                                onClose(artifact.id);
                            }}
                        >
                            <X className="size-2.5" />
                        </button>
                    </div>
                );
            })}
        </div>
    );
}
