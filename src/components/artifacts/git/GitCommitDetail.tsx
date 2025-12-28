import { memo, useMemo } from 'react';
import useSWR from 'swr';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import { GitCommitDetail as GitCommitDetailType } from '@/types/git';
import { Button } from '@/components/ui/button';
import { ScrollArea } from '@/components/ui/scroll-area';
import { X, Loader2, FileText, Plus, Minus } from 'lucide-react';
import { formatDistanceToNow } from 'date-fns';

interface GitCommitDetailProps {
    workspaceId: string;
    hash: string;
    onClose: () => void;
}

interface DiffFile {
    path: string;
    additions: number;
    deletions: number;
    chunks: DiffChunk[];
}

interface DiffChunk {
    header: string;
    lines: DiffLine[];
}

interface DiffLine {
    type: 'context' | 'addition' | 'deletion' | 'header';
    content: string;
}

function parseDiff(diff: string): DiffFile[] {
    const files: DiffFile[] = [];
    const parts = diff.split(/^diff --git /m).filter(Boolean);

    for (const part of parts) {
        const lines = ('diff --git ' + part).split('\n');
        const headerMatch = lines[0].match(/^diff --git a\/(.*) b\/(.*)$/);
        if (!headerMatch) continue;

        const path = headerMatch[2];
        const file: DiffFile = {
            path,
            additions: 0,
            deletions: 0,
            chunks: [],
        };

        let currentChunk: DiffChunk | null = null;

        for (let i = 1; i < lines.length; i++) {
            const line = lines[i];

            // Skip metadata lines
            if (
                line.startsWith('index ') ||
                line.startsWith('---') ||
                line.startsWith('+++') ||
                line.startsWith('new file') ||
                line.startsWith('deleted file')
            ) {
                continue;
            }

            // Chunk header
            if (line.startsWith('@@')) {
                if (currentChunk) {
                    file.chunks.push(currentChunk);
                }
                currentChunk = {
                    header: line,
                    lines: [],
                };
                continue;
            }

            if (!currentChunk) continue;

            if (line.startsWith('+')) {
                file.additions++;
                currentChunk.lines.push({ type: 'addition', content: line.substring(1) });
            } else if (line.startsWith('-')) {
                file.deletions++;
                currentChunk.lines.push({ type: 'deletion', content: line.substring(1) });
            } else if (line.startsWith(' ') || line === '') {
                currentChunk.lines.push({ type: 'context', content: line.substring(1) || '' });
            }
        }

        if (currentChunk) {
            file.chunks.push(currentChunk);
        }

        files.push(file);
    }

    return files;
}

export const GitCommitDetail = memo(function GitCommitDetail({ workspaceId, hash, onClose }: GitCommitDetailProps) {
    const { data, isLoading, error } = useSWR<GitCommitDetailType>(
        workspaceId && hash ? ['git-commit-detail', workspaceId, hash] : null,
        () => workspaceApiClient.getCommitDetail(workspaceId, hash),
        {
            revalidateOnFocus: false,
            dedupingInterval: 10000,
        }
    );

    const parsedDiff = useMemo(() => {
        if (!data?.diff) return [];
        return parseDiff(data.diff);
    }, [data?.diff]);

    if (isLoading) {
        return (
            <div className="h-full flex items-center justify-center text-muted-foreground">
                <Loader2 className="size-4 animate-spin mr-2" />
                Loading commit details...
            </div>
        );
    }

    if (error || !data) {
        return (
            <div className="h-full flex flex-col items-center justify-center text-muted-foreground gap-2">
                <p className="text-sm">Failed to load commit details</p>
                <Button variant="outline" size="sm" onClick={onClose}>
                    Close
                </Button>
            </div>
        );
    }

    const timeAgo = formatDistanceToNow(new Date(data.date), { addSuffix: true });

    return (
        <div className="h-full flex flex-col">
            {/* Header */}
            <div className="flex items-center justify-between p-3 border-b">
                <div className="flex items-center gap-2">
                    <code className="text-xs font-mono text-primary">{data.shortHash}</code>
                    <span className="text-xs text-muted-foreground">{timeAgo}</span>
                </div>
                <Button variant="ghost" size="sm" className="h-6 w-6 p-0" onClick={onClose}>
                    <X className="size-4" />
                </Button>
            </div>

            <ScrollArea className="flex-1">
                <div className="p-3 space-y-4">
                    {/* Commit info */}
                    <div className="space-y-2">
                        <h3 className="text-sm font-medium">{data.message}</h3>
                        {data.body && <p className="text-sm text-muted-foreground whitespace-pre-wrap">{data.body}</p>}
                        <div className="flex items-center gap-4 text-xs text-muted-foreground">
                            <span>{data.author}</span>
                            <span>{data.authorEmail}</span>
                        </div>
                    </div>

                    {/* Stats */}
                    <div className="flex items-center gap-4 text-xs">
                        <span className="flex items-center gap-1">
                            <FileText className="size-3" />
                            {data.stats.filesChanged} file{data.stats.filesChanged !== 1 ? 's' : ''} changed
                        </span>
                        <span className="flex items-center gap-1 text-green-500">
                            <Plus className="size-3" />
                            {data.stats.additions}
                        </span>
                        <span className="flex items-center gap-1 text-red-500">
                            <Minus className="size-3" />
                            {data.stats.deletions}
                        </span>
                    </div>

                    {/* Diff */}
                    <div className="space-y-4">
                        {parsedDiff.map((file, fileIndex) => (
                            <div key={fileIndex} className="border rounded-md overflow-hidden">
                                {/* File header */}
                                <div className="flex items-center justify-between px-3 py-1.5 bg-muted/50 border-b">
                                    <span className="text-xs font-mono truncate">{file.path}</span>
                                    <div className="flex items-center gap-2 text-xs">
                                        <span className="text-green-500">+{file.additions}</span>
                                        <span className="text-red-500">-{file.deletions}</span>
                                    </div>
                                </div>

                                {/* Chunks */}
                                <div className="text-xs font-mono overflow-x-auto">
                                    {file.chunks.map((chunk, chunkIndex) => (
                                        <div key={chunkIndex}>
                                            {/* Chunk header */}
                                            <div className="px-3 py-1 bg-blue-500/10 text-blue-400">{chunk.header}</div>

                                            {/* Lines */}
                                            {chunk.lines.map((line, lineIndex) => (
                                                <div
                                                    key={lineIndex}
                                                    className={`px-3 py-0.5 whitespace-pre ${
                                                        line.type === 'addition'
                                                            ? 'bg-green-500/10 text-green-400'
                                                            : line.type === 'deletion'
                                                              ? 'bg-red-500/10 text-red-400'
                                                              : 'text-muted-foreground'
                                                    }`}
                                                >
                                                    <span className="select-none mr-2 text-muted-foreground/50">
                                                        {line.type === 'addition' ? '+' : line.type === 'deletion' ? '-' : ' '}
                                                    </span>
                                                    {line.content}
                                                </div>
                                            ))}
                                        </div>
                                    ))}
                                </div>
                            </div>
                        ))}
                    </div>
                </div>
            </ScrollArea>
        </div>
    );
});
