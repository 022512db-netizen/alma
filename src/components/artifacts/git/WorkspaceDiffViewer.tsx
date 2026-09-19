import { memo, useMemo, useCallback, useState, useEffect, useRef } from 'react';
import i18n from '@/lib/i18n';
import useSWR from 'swr';
import { diffLines } from 'diff';
import { chatApiClient } from '@/services/chatApiClient';
import { ThreadFileChange, ThreadFileWriteChange, ThreadFileEditChange } from '@/types';
import { Button } from '@/components/ui/button';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { Loader2, FileText, RefreshCw, AlertCircle, FileCode, FilePen, ChevronRight, ChevronDown } from 'lucide-react';
import { highlightCode, highlightLines } from '@/lib/shikiHighlighter';
import { useTheme } from '@/hooks/useTheme';
import { cn } from '@/lib/utils';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';

// Map file extensions to language identifiers
function getLanguageFromPath(filePath: string): string {
    const ext = filePath.split('.').pop()?.toLowerCase();
    const languageMap: Record<string, string> = {
        js: 'javascript',
        jsx: 'jsx',
        ts: 'typescript',
        tsx: 'tsx',
        py: 'python',
        rb: 'ruby',
        go: 'go',
        rs: 'rust',
        java: 'java',
        kt: 'kotlin',
        swift: 'swift',
        c: 'c',
        cpp: 'cpp',
        h: 'c',
        hpp: 'cpp',
        cs: 'csharp',
        php: 'php',
        html: 'html',
        css: 'css',
        scss: 'scss',
        sass: 'sass',
        less: 'less',
        json: 'json',
        yaml: 'yaml',
        yml: 'yaml',
        xml: 'xml',
        md: 'markdown',
        sql: 'sql',
        sh: 'bash',
        bash: 'bash',
        zsh: 'bash',
        ps1: 'powershell',
        dockerfile: 'docker',
        toml: 'toml',
        ini: 'ini',
        vim: 'vim',
        lua: 'lua',
        r: 'r',
        scala: 'scala',
        clj: 'clojure',
        ex: 'elixir',
        exs: 'elixir',
        erl: 'erlang',
        hs: 'haskell',
        ml: 'ocaml',
        fs: 'fsharp',
        graphql: 'graphql',
        gql: 'graphql',
        vue: 'vue',
        svelte: 'svelte',
    };
    return languageMap[ext || ''] || 'text';
}

// Get file name from path
function getFileName(filePath: string): string {
    return filePath.split('/').pop() || filePath;
}

// Format bytes to human readable
function formatBytes(bytes: number): string {
    if (bytes === 0) return '0 B';
    const k = 1024;
    const sizes = ['B', 'KB', 'MB', 'GB'];
    const i = Math.floor(Math.log(bytes) / Math.log(k));
    return parseFloat((bytes / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i];
}

// Type guard
function isWriteChange(change: ThreadFileChange): change is ThreadFileWriteChange {
    return change.type === 'write';
}

type DiffLineType = 'added' | 'removed' | 'unchanged';

interface DiffHighlight {
    old: string[];
    new: string[];
}

// Syntax-color both sides of a diff once it is on screen. Each side is
// highlighted as its own snippet (that is all the diff has), and the result
// is looked up per line by `source`/`index` from computeLineDiff. Null until
// shiki answers, or if it cannot — the diff then shows plain text, as before.
function useDiffHighlight(oldStr: string, newStr: string, filePath: string, enabled: boolean): DiffHighlight | null {
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';
    const [highlight, setHighlight] = useState<DiffHighlight | null>(null);

    useEffect(() => {
        if (!enabled) return;
        let cancelled = false;
        setHighlight(null);
        const language = getLanguageFromPath(filePath);
        Promise.all([highlightLines(oldStr, language, isDark), highlightLines(newStr, language, isDark)])
            .then(([oldLines, newLines]) => {
                if (!cancelled) setHighlight({ old: oldLines, new: newLines });
            })
            .catch(() => {
                if (!cancelled) setHighlight(null);
            });
        return () => {
            cancelled = true;
        };
    }, [enabled, oldStr, newStr, filePath, isDark]);

    return enabled ? highlight : null;
}

function DiffLines({ lines, highlight }: { lines: ReturnType<typeof computeLineDiff>['lines']; highlight: DiffHighlight | null }) {
    return (
        <>
            {lines.map((item, idx) => (
                <DiffLine key={idx} line={item.line} type={item.type} html={highlight ? highlight[item.source][item.index] : undefined} />
            ))}
        </>
    );
}

// Compute a unified line diff between two strings (shared by edit and rewrite views)
function computeLineDiff(oldStr: string, newStr: string) {
    const changes = diffLines(oldStr, newStr);
    let addedLines = 0;
    let removedLines = 0;
    // `source` says which side a line came from and its line index there, so
    // a highlighter that ran over the whole old/new text can hand back the
    // colored version of exactly this line.
    const lines: Array<{ line: string; type: DiffLineType; source: 'old' | 'new'; index: number }> = [];
    let oldIndex = 0;
    let newIndex = 0;

    for (const change of changes) {
        const changeLines = change.value.split('\n');
        // Remove trailing empty string from split if the value ends with \n
        if (changeLines[changeLines.length - 1] === '') {
            changeLines.pop();
        }

        for (const line of changeLines) {
            if (change.added) {
                lines.push({ line, type: 'added', source: 'new', index: newIndex++ });
                addedLines++;
            } else if (change.removed) {
                lines.push({ line, type: 'removed', source: 'old', index: oldIndex++ });
                removedLines++;
            } else {
                lines.push({ line, type: 'unchanged', source: 'new', index: newIndex++ });
                oldIndex++;
            }
        }
    }

    return { lines, addedLines, removedLines };
}

interface FileWriteItemProps {
    fileChange: ThreadFileWriteChange;
    isExpanded: boolean;
    onToggle: () => void;
    highlightedContent: string | null;
}

const FileWriteItem = memo(function FileWriteItem({ fileChange, isExpanded, onToggle, highlightedContent }: FileWriteItemProps) {
    const lineCount = fileChange.content.split('\n').length;
    // A re-Write of a path written earlier in the thread renders as a diff
    // against the previous content instead of dumping the full file again.
    const isRewrite = fileChange.previousContent !== undefined;
    const diffResult = useMemo(
        () => (isRewrite ? computeLineDiff(fileChange.previousContent!, fileChange.content) : null),
        [isRewrite, fileChange.previousContent, fileChange.content]
    );
    const highlight = useDiffHighlight(fileChange.previousContent ?? '', fileChange.content, fileChange.filePath, isRewrite && isExpanded);

    return (
        <div className="border-b border-border/50 last:border-b-0">
            <button
                className={cn('w-full flex items-center gap-2 px-3 py-2 hover:bg-muted/50 text-left transition-colors', isExpanded && 'bg-muted/30')}
                onClick={onToggle}
            >
                {isExpanded ? (
                    <ChevronDown className="size-4 text-muted-foreground/70 shrink-0" />
                ) : (
                    <ChevronRight className="size-4 text-muted-foreground/70 shrink-0" />
                )}
                <FileCode className="size-4 text-emerald-600/70 dark:text-emerald-400/70 shrink-0" />
                <span className="flex-1 truncate text-left text-sm font-medium text-foreground/80">{getFileName(fileChange.filePath)}</span>
                <span className="text-[10px] px-1.5 py-0.5 rounded-sm bg-muted text-muted-foreground shrink-0 font-medium min-w-[38px] text-center">
                    {isRewrite ? 'rewrite' : 'write'}
                </span>
                {diffResult ? (
                    <span className="text-xs text-muted-foreground/70 shrink-0">
                        <span className="text-rose-600/70 dark:text-rose-400/70">-{diffResult.removedLines}</span>
                        <span className="mx-0.5 text-muted-foreground/50">/</span>
                        <span className="text-emerald-600/70 dark:text-emerald-400/70">+{diffResult.addedLines}</span>
                    </span>
                ) : (
                    <span className="text-xs text-muted-foreground/70 shrink-0">{formatBytes(fileChange.bytesWritten)}</span>
                )}
                <span className="text-xs text-muted-foreground/70 shrink-0 hidden sm:inline">{i18n.t('artifactsUi.linesCount', { n: lineCount })}</span>
            </button>

            {/* File path */}
            <div className={cn('px-3 pb-1 text-xs text-muted-foreground/70 truncate', !isExpanded && 'hidden')}>{fileChange.filePath}</div>

            {/* Expanded content view */}
            {isExpanded &&
                (diffResult ? (
                    <div className="border-t border-border/50 bg-background">
                        <div className="overflow-x-auto py-1">
                            {diffResult.lines.length > 0 ? (
                                <DiffLines lines={diffResult.lines} highlight={highlight} />
                            ) : (
                                <div className="px-3 py-2 text-xs text-muted-foreground">({i18n.t('artifactsUi.noChanges')})</div>
                            )}
                        </div>
                    </div>
                ) : (
                    <div className="border-t bg-background">
                        <div className="overflow-x-auto">
                            {highlightedContent ? (
                                <pre className="text-xs p-3 leading-relaxed" dangerouslySetInnerHTML={{ __html: highlightedContent }} />
                            ) : (
                                <pre className="text-xs p-3 text-muted-foreground leading-relaxed whitespace-pre-wrap break-all">{fileChange.content}</pre>
                            )}
                        </div>
                    </div>
                ))}
        </div>
    );
});

interface FileEditItemProps {
    fileChange: ThreadFileEditChange;
    isExpanded: boolean;
    onToggle: () => void;
}

// Render a single diff line. With `html` (a shiki-colored fragment of the same
// line) the tokens keep their own colors and only the row background says
// added/removed; without it the whole line takes the change tint.
function DiffLine({ line, type, html }: { line: string; type: DiffLineType; html?: string }) {
    const prefix = type === 'added' ? '+' : type === 'removed' ? '-' : ' ';
    const bgClass =
        type === 'added' ? 'bg-emerald-500/[0.04] dark:bg-emerald-500/[0.06]' : type === 'removed' ? 'bg-rose-500/[0.04] dark:bg-rose-500/[0.06]' : '';
    const textClass =
        type === 'added'
            ? 'text-emerald-700/80 dark:text-emerald-400/70'
            : type === 'removed'
              ? 'text-rose-700/80 dark:text-rose-400/70'
              : 'text-foreground/70';
    const prefixClass =
        type === 'added'
            ? 'text-emerald-600/60 dark:text-emerald-500/60'
            : type === 'removed'
              ? 'text-rose-600/60 dark:text-rose-500/60'
              : 'text-muted-foreground/50';

    return (
        <div className={cn('flex text-xs leading-relaxed', bgClass)}>
            <span className={cn('w-5 shrink-0 text-center select-none', prefixClass)}>{prefix}</span>
            {html !== undefined ? (
                <span className="flex-1 whitespace-pre-wrap break-all pr-3" dangerouslySetInnerHTML={{ __html: html || ' ' }} />
            ) : (
                <span className={cn('flex-1 whitespace-pre-wrap break-all pr-3', textClass)}>{line || ' '}</span>
            )}
        </div>
    );
}

const FileEditItem = memo(function FileEditItem({ fileChange, isExpanded, onToggle }: FileEditItemProps) {
    // Compute diff
    const diffResult = useMemo(() => computeLineDiff(fileChange.oldString, fileChange.newString), [fileChange.oldString, fileChange.newString]);
    const highlight = useDiffHighlight(fileChange.oldString, fileChange.newString, fileChange.filePath, isExpanded);

    const lineDiff = diffResult.addedLines - diffResult.removedLines;

    return (
        <div className="border-b border-border/50 last:border-b-0">
            <button
                className={cn('w-full flex items-center gap-2 px-3 py-2 hover:bg-muted/50 text-left transition-colors', isExpanded && 'bg-muted/30')}
                onClick={onToggle}
            >
                {isExpanded ? (
                    <ChevronDown className="size-4 text-muted-foreground/70 shrink-0" />
                ) : (
                    <ChevronRight className="size-4 text-muted-foreground/70 shrink-0" />
                )}
                <FilePen className="size-4 text-sky-600/70 dark:text-sky-400/70 shrink-0" />
                <span className="flex-1 truncate text-left text-sm font-medium text-foreground/80">{getFileName(fileChange.filePath)}</span>
                <span className="text-[10px] px-1.5 py-0.5 rounded-sm bg-muted text-muted-foreground shrink-0 font-medium min-w-[38px] text-center">edit</span>
                {fileChange.replaceAll && <span className="text-[10px] px-1.5 py-0.5 rounded-sm bg-muted text-muted-foreground/70 shrink-0">all</span>}
                <span className="text-xs text-muted-foreground/70 shrink-0">
                    <span className="text-rose-600/70 dark:text-rose-400/70">-{diffResult.removedLines}</span>
                    <span className="mx-0.5 text-muted-foreground/50">/</span>
                    <span className="text-emerald-600/70 dark:text-emerald-400/70">+{diffResult.addedLines}</span>
                    {lineDiff !== 0 && (
                        <span className="text-muted-foreground/50 ml-1">
                            ({lineDiff > 0 ? '+' : ''}
                            {lineDiff})
                        </span>
                    )}
                </span>
            </button>

            {/* File path */}
            <div className={cn('px-3 pb-1 text-xs text-muted-foreground/70 truncate', !isExpanded && 'hidden')}>{fileChange.filePath}</div>

            {/* Expanded unified diff view */}
            {isExpanded && (
                <div className="border-t border-border/50 bg-background">
                    <div className="overflow-x-auto py-1">
                        {diffResult.lines.length > 0 ? (
                            <DiffLines lines={diffResult.lines} highlight={highlight} />
                        ) : (
                            <div className="px-3 py-2 text-xs text-muted-foreground">({i18n.t('artifactsUi.noChanges')})</div>
                        )}
                    </div>
                </div>
            )}
        </div>
    );
});

export const WorkspaceDiffViewer = memo(function WorkspaceDiffViewer() {
    const { threadId } = useArtifactWorkspaceContext();
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';
    const [expandedItems, setExpandedItems] = useState<Set<string>>(new Set());
    const [highlightedContents, setHighlightedContents] = useState<Map<string, string>>(new Map());

    // Fetch thread file changes
    const {
        data: fileChangesData,
        isLoading,
        error,
        mutate: refreshFileChanges,
    } = useSWR(threadId ? ['thread-file-writes', threadId] : null, () => chatApiClient.getThreadFileWrites(threadId!), {
        revalidateOnFocus: true,
        refreshInterval: 5000,
        dedupingInterval: 2000,
    });

    const fileChanges = useMemo(() => fileChangesData?.fileWrites || [], [fileChangesData?.fileWrites]);

    // Get unique key for a change item
    const getChangeKey = useCallback((change: ThreadFileChange) => `${change.type}-${change.filePath}-${change.toolCallId}`, []);

    // Live mirror so the effect below can read the cache without depending on
    // it. The previous version had `highlightedContents` in its deps AND set a
    // brand-new Map every run — a self-retriggering infinite effect loop that
    // pegged the renderer the moment any file was expanded (user report: the
    // whole window locks up until the tab is switched, which unmounts this).
    const highlightedContentsRef = useRef(highlightedContents);
    highlightedContentsRef.current = highlightedContents;

    // Theme flips invalidate the highlighted HTML (colors are baked in).
    useEffect(() => {
        setHighlightedContents(new Map());
    }, [isDark]);

    // Highlight expanded files
    useEffect(() => {
        if (expandedItems.size === 0 || fileChanges.length === 0) return;
        let cancelled = false;

        (async () => {
            const updates: Array<[string, string]> = [];
            for (const key of expandedItems) {
                if (highlightedContentsRef.current.has(key)) continue;
                const change = fileChanges.find(c => getChangeKey(c) === key);
                if (!change || !isWriteChange(change)) continue;
                // Edit changes and rewrites render as diffs directly, no highlighting needed.
                if (change.previousContent !== undefined) continue;

                const language = getLanguageFromPath(change.filePath);
                try {
                    const html = await highlightCode(change.content, language, isDark);
                    const codeMatch = html.match(/<code[^>]*>([\s\S]*?)<\/code>/);
                    updates.push([key, codeMatch ? codeMatch[1] : change.content.replace(/</g, '&lt;').replace(/>/g, '&gt;')]);
                } catch {
                    updates.push([key, change.content.replace(/</g, '&lt;').replace(/>/g, '&gt;')]);
                }
            }
            // Only set state when something actually changed — and merge into
            // the previous map instead of replacing it, so this effect never
            // manufactures a new identity for unchanged content.
            if (cancelled || updates.length === 0) return;
            setHighlightedContents(prev => {
                const next = new Map(prev);
                for (const [k, v] of updates) next.set(k, v);
                return next;
            });
        })();

        return () => {
            cancelled = true;
        };
    }, [expandedItems, fileChanges, isDark, getChangeKey]);

    const toggleItem = useCallback((key: string) => {
        setExpandedItems(prev => {
            const next = new Set(prev);
            if (next.has(key)) {
                next.delete(key);
            } else {
                next.add(key);
            }
            return next;
        });
    }, []);

    // Calculate stats
    const stats = useMemo(() => {
        let writeCount = 0;
        let editCount = 0;
        let totalBytes = 0;

        for (const change of fileChanges) {
            if (isWriteChange(change)) {
                writeCount++;
                totalBytes += change.bytesWritten;
            } else {
                editCount++;
            }
        }

        return { writeCount, editCount, totalCount: fileChanges.length, totalBytes };
    }, [fileChanges]);

    if (!threadId) {
        return (
            <div className="h-full flex flex-col items-center justify-center text-muted-foreground gap-3 p-4">
                <FileText className="size-8 opacity-50" />
                <div className="text-center">
                    <p className="text-sm font-medium">{i18n.t('artifactsUi.noThreadSelected')}</p>
                    <p className="text-xs text-muted-foreground/70 mt-1">{i18n.t('artifactsUi.selectConversationHint')}</p>
                </div>
            </div>
        );
    }

    if (isLoading) {
        return (
            <div className="h-full flex items-center justify-center text-muted-foreground">
                <Loader2 className="size-4 animate-spin mr-2" />
                {i18n.t('artifactsUi.loadingFileChanges')}
            </div>
        );
    }

    if (error) {
        return (
            <div className="h-full flex flex-col items-center justify-center text-muted-foreground gap-2 p-4">
                <AlertCircle className="size-8 text-destructive/50" />
                <p className="text-sm">{i18n.t('artifactsUi.failedFileChanges')}</p>
                <Button variant="outline" size="sm" onClick={() => refreshFileChanges()}>
                    <RefreshCw className="size-3.5 mr-1.5" />
                    {i18n.t('artifactsUi.retry')}
                </Button>
            </div>
        );
    }

    if (fileChanges.length === 0) {
        return (
            <div className="h-full flex flex-col items-center justify-center text-muted-foreground gap-3 p-4">
                <FileText className="size-8 opacity-50" />
                <div className="text-center">
                    <p className="text-sm font-medium">{i18n.t('artifactsUi.noFileChanges')}</p>
                    <p className="text-xs text-muted-foreground/70 mt-1">{i18n.t('artifactsUi.aiFilesHint')}</p>
                </div>
                <Button variant="outline" size="sm" onClick={() => refreshFileChanges()}>
                    <RefreshCw className="size-3.5 mr-1.5" />
                    {i18n.t('common.refresh')}
                </Button>
            </div>
        );
    }

    return (
        <div className="h-full flex flex-col">
            {/* Header with stats */}
            <div className="flex items-center justify-between p-3 border-b border-border/50">
                <div className="flex items-center gap-3 min-w-0 flex-wrap">
                    <span className="text-sm font-medium text-foreground/80">{i18n.t('artifactsUi.changesCount', { n: stats.totalCount })}</span>
                    <div className="flex items-center gap-2 text-xs text-muted-foreground/70">
                        {stats.writeCount > 0 && (
                            <span className="flex items-center gap-1">
                                <FileCode className="size-3 text-emerald-600/60 dark:text-emerald-400/60" />
                                {i18n.t('artifactsUi.writesCount', { n: stats.writeCount })}
                            </span>
                        )}
                        {stats.editCount > 0 && (
                            <span className="flex items-center gap-1">
                                <FilePen className="size-3 text-sky-600/60 dark:text-sky-400/60" />
                                {i18n.t('artifactsUi.editsCount', { n: stats.editCount })}
                            </span>
                        )}
                        {stats.totalBytes > 0 && <span>{formatBytes(stats.totalBytes)}</span>}
                    </div>
                </div>
                <Button
                    variant="ghost"
                    size="icon"
                    className="size-6 shrink-0 text-muted-foreground/70 hover:text-muted-foreground"
                    onClick={() => refreshFileChanges()}
                >
                    <RefreshCw className="size-3.5" />
                </Button>
            </div>

            <OverflowContainer className="flex-1 min-h-0">
                <div className="divide-y">
                    {fileChanges.map(change => {
                        const key = getChangeKey(change);
                        const isExpanded = expandedItems.has(key);

                        if (isWriteChange(change)) {
                            return (
                                <FileWriteItem
                                    key={key}
                                    fileChange={change}
                                    isExpanded={isExpanded}
                                    onToggle={() => toggleItem(key)}
                                    highlightedContent={highlightedContents.get(key) || null}
                                />
                            );
                        } else {
                            return <FileEditItem key={key} fileChange={change} isExpanded={isExpanded} onToggle={() => toggleItem(key)} />;
                        }
                    })}
                </div>
            </OverflowContainer>
        </div>
    );
});
