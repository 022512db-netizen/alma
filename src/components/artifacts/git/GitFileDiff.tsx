import { memo, useMemo } from 'react';
import useSWR from 'swr';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import { Button } from '@/components/ui/button';
import { ScrollArea } from '@/components/ui/scroll-area';
import { X, Loader2 } from 'lucide-react';
import { useTheme } from '@/hooks/useTheme';
import { PatchDiff } from '@pierre/diffs/react';
import type { FileDiffOptions } from '@pierre/diffs';

interface GitFileDiffProps {
    workspaceId: string;
    filePath: string;
    staged: boolean;
    onClose: () => void;
}

// Count additions and deletions from a git diff string
function countDiffStats(diff: string): { additions: number; deletions: number } {
    let additions = 0;
    let deletions = 0;

    const lines = diff.split('\n');
    for (const line of lines) {
        // Skip metadata lines
        if (
            line.startsWith('diff --git') ||
            line.startsWith('index ') ||
            line.startsWith('---') ||
            line.startsWith('+++') ||
            line.startsWith('new file') ||
            line.startsWith('deleted file') ||
            line.startsWith('@@')
        ) {
            continue;
        }

        if (line.startsWith('+')) {
            additions++;
        } else if (line.startsWith('-')) {
            deletions++;
        }
    }

    return { additions, deletions };
}

export const GitFileDiff = memo(function GitFileDiff({ workspaceId, filePath, staged, onClose }: GitFileDiffProps) {
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';

    const { data, isLoading, error } = useSWR<{ diff: string }>(
        workspaceId && filePath ? ['git-file-diff', workspaceId, filePath, staged] : null,
        () => workspaceApiClient.getGitDiff(workspaceId, filePath, staged),
        {
            revalidateOnFocus: false,
            dedupingInterval: 5000,
        }
    );

    const diffStats = useMemo(() => {
        if (!data?.diff) return { additions: 0, deletions: 0 };
        return countDiffStats(data.diff);
    }, [data?.diff]);

    // Custom CSS for more subtle colors
    const customCSS = `
        /* Style the separator/expand bar */
        [data-separator] {
            background-color: transparent !important;
            min-height: 28px !important;
        }
        [data-separator-wrapper] {
            background-color: transparent !important;
            opacity: 0.5;
            font-size: 11px;
        }
        [data-separator-content] {
            background-color: transparent !important;
            height: 28px !important;
        }
        [data-expand-button] {
            background-color: transparent !important;
            width: 24px !important;
            height: 24px !important;
            opacity: 0.4;
        }
        [data-expand-button]:hover {
            opacity: 0.8;
        }
        :host {
            /* Muted text colors for +/- indicators */
            --diffs-addition-color-override: rgba(74, 222, 128, 0.7);
            --diffs-deletion-color-override: rgba(248, 113, 113, 0.7);
            /* Muted line number colors */
            --diffs-fg-number-addition-override: rgba(74, 222, 128, 0.6);
            --diffs-fg-number-deletion-override: rgba(248, 113, 113, 0.6);
            /* Subtle background colors */
            --diffs-bg-addition-override: rgba(34, 197, 94, 0.08);
            --diffs-bg-addition-number-override: rgba(34, 197, 94, 0.12);
            --diffs-bg-addition-hover-override: rgba(34, 197, 94, 0.15);
            --diffs-bg-addition-emphasis-override: rgba(34, 197, 94, 0.2);
            --diffs-bg-deletion-override: rgba(239, 68, 68, 0.08);
            --diffs-bg-deletion-number-override: rgba(239, 68, 68, 0.12);
            --diffs-bg-deletion-hover-override: rgba(239, 68, 68, 0.15);
            --diffs-bg-deletion-emphasis-override: rgba(239, 68, 68, 0.2);
        }
    `;

    const diffOptions: FileDiffOptions<undefined> = useMemo(
        () => ({
            theme: {
                dark: 'github-dark',
                light: 'github-light',
            },
            themeType: isDark ? 'dark' : 'light',
            diffStyle: 'unified',
            diffIndicators: 'classic',
            disableFileHeader: true,
            overflow: 'scroll',
            lineDiffType: 'word',
            hunkSeparators: 'metadata',
            unsafeCSS: customCSS,
        }),
        [isDark, customCSS]
    );

    if (isLoading) {
        return (
            <div className="h-full flex items-center justify-center text-muted-foreground">
                <Loader2 className="size-4 animate-spin mr-2" />
                Loading diff...
            </div>
        );
    }

    if (error || !data) {
        return (
            <div className="h-full flex flex-col items-center justify-center text-muted-foreground gap-2">
                <p className="text-sm">Failed to load diff</p>
                <Button variant="outline" size="sm" onClick={onClose}>
                    Close
                </Button>
            </div>
        );
    }

    if (!data.diff || data.diff.trim() === '') {
        return (
            <div className="h-full flex flex-col items-center justify-center text-muted-foreground gap-2">
                <p className="text-sm">No changes</p>
                <Button variant="outline" size="sm" onClick={onClose}>
                    Close
                </Button>
            </div>
        );
    }

    const fileName = filePath.split('/').pop() ?? filePath;

    return (
        <div className="h-full flex flex-col">
            {/* Header */}
            <div className="flex items-center justify-between p-3 border-b">
                <div className="flex items-center gap-2 min-w-0">
                    <span className="text-sm font-medium truncate" title={filePath}>
                        {fileName}
                    </span>
                    <span className="text-xs text-muted-foreground shrink-0">{staged ? '(staged)' : '(unstaged)'}</span>
                    <div className="flex items-center gap-2 text-xs shrink-0">
                        <span className="text-green-500">+{diffStats.additions}</span>
                        <span className="text-red-500">-{diffStats.deletions}</span>
                    </div>
                </div>
                <Button variant="ghost" size="icon" className="size-6 shrink-0" onClick={onClose}>
                    <X className="size-4" />
                </Button>
            </div>

            <ScrollArea className="flex-1">
                <div className="text-xs font-mono [&_pre]:!m-0 [&_pre]:!rounded-none">
                    <PatchDiff patch={data.diff} options={diffOptions} />
                </div>
            </ScrollArea>
        </div>
    );
});
