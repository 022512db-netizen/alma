import { memo, useMemo, useState, useEffect, useLayoutEffect, useDeferredValue, useRef, useCallback, Suspense, lazy, type AnchorHTMLAttributes } from 'react';
import i18n from '@/lib/i18n';
import {
    Loader2,
    FileCode,
    PenLine,
    Quote,
    Code,
    Eye,
    PanelLeftOpen,
    FileWarning,
    Pencil,
    Save,
    X,
    ExternalLink as ExternalLinkIcon,
    Languages,
    Paperclip,
    MessageSquareQuote,
    FolderOpen,
    LocateFixed,
    Globe,
    WrapText,
    FileX,
} from 'lucide-react';
import { Button } from '@/components/ui/button';
import { highlightCode } from '@/lib/shikiHighlighter';
import { useTheme, useSettings } from '@/hooks';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { cn } from '@/lib/utils';
import { useVirtualizer } from '@tanstack/react-virtual';
import { useSetAtom } from 'jotai';
import { fileQuoteAtom } from '@/atoms/quote';
import { makeComposerSend, pendingComposerSendAtom } from '@/atoms/references';
import { normalizeSelectionActions, quickAskMessage, type SelectionAction } from '@/lib/references/selectionActions';
import { useAddScratchReference } from '@/components/references/scratchReferences';
import { getFileTypeInfo, isBinaryFileType } from '@/lib/fileTypeUtils';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { Streamdown, defaultRemarkPlugins } from 'streamdown';
import remarkMath from 'remark-math';
import { normalizeMarkdownMath } from '@/lib/markdownMath';
import { offersTranslation, useInlineTranslate } from '@/hooks/useInlineTranslate';
import { withGfmOptions } from '@/lib/markdownGfm';

// Lazy load preview components for binary files
const ImagePreview = lazy(() => import('./previews/ImagePreview').then(m => ({ default: m.ImagePreview })));
const VideoPreview = lazy(() => import('./previews/VideoPreview').then(m => ({ default: m.VideoPreview })));
const AudioPreview = lazy(() => import('./previews/AudioPreview').then(m => ({ default: m.AudioPreview })));
const PdfPreview = lazy(() => import('./previews/PdfPreview').then(m => ({ default: m.PdfPreview })));
const DocxPreview = lazy(() => import('./previews/DocxPreview').then(m => ({ default: m.DocxPreview })));
const ExcelPreview = lazy(() => import('./previews/ExcelPreview').then(m => ({ default: m.ExcelPreview })));
const PptxPreview = lazy(() => import('./previews/PptxPreview').then(m => ({ default: m.PptxPreview })));
const ZipPreview = lazy(() => import('./previews/ZipPreview').then(m => ({ default: m.ZipPreview })));
const UnsupportedPreview = lazy(() => import('./previews/UnsupportedPreview').then(m => ({ default: m.UnsupportedPreview })));

// Custom link component that opens URLs in the default browser
const ExternalLink = ({ href, className, children, ...props }: AnchorHTMLAttributes<HTMLAnchorElement>) => {
    const handleClick = useCallback(
        (e: React.MouseEvent<HTMLAnchorElement>) => {
            if (href && (href.startsWith('http://') || href.startsWith('https://'))) {
                e.preventDefault();
                window.systemFile?.openExternal(href).catch(err => {
                    console.error('Failed to open external URL:', err);
                });
            }
        },
        [href]
    );

    return (
        <a href={href} className={className} rel="noreferrer" target="_blank" onClick={handleClick} {...props}>
            {children}
        </a>
    );
};

// Helper to detect if file is markdown
function isMarkdownFile(filePath: string): boolean {
    const ext = filePath.split('.').pop()?.toLowerCase() || '';
    return ext === 'md' || ext === 'mdx' || ext === 'markdown';
}

// Helper to detect language from file extension
function getLanguageFromPath(filePath: string): string {
    const ext = filePath.split('.').pop()?.toLowerCase() || '';
    const langMap: Record<string, string> = {
        ts: 'typescript',
        tsx: 'tsx',
        js: 'javascript',
        jsx: 'jsx',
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
        less: 'less',
        json: 'json',
        yaml: 'yaml',
        yml: 'yaml',
        md: 'markdown',
        sql: 'sql',
        sh: 'bash',
        bash: 'bash',
        zsh: 'bash',
        xml: 'xml',
        toml: 'toml',
        ini: 'ini',
        vue: 'vue',
        svelte: 'svelte',
    };
    return langMap[ext] || 'plaintext';
}

// Loading fallback component
function LoadingFallback() {
    return (
        <div className="flex items-center justify-center h-full">
            <Loader2 className="size-6 animate-spin text-muted-foreground" />
        </div>
    );
}

// Human-readable byte size (e.g. "12.4 MB")
function formatBytes(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    const units = ['KB', 'MB', 'GB', 'TB'];
    let value = bytes / 1024;
    let unitIndex = 0;
    while (value >= 1024 && unitIndex < units.length - 1) {
        value /= 1024;
        unitIndex++;
    }
    return `${value.toFixed(value >= 100 || Number.isInteger(value) ? 0 : 1)} ${units[unitIndex]}`;
}

// Shown instead of the preview when a file is too large to render safely. Rendering a
// huge file inline would freeze the renderer, so we withhold it behind an explicit opt-in.
function LargeFileWarning({ size, onPreviewAnyway }: { size: number | null; onPreviewAnyway: () => void }) {
    return (
        <div className="h-full flex flex-col items-center justify-center gap-3 px-6 text-center text-muted-foreground">
            <FileWarning className="size-12 opacity-50" />
            <div className="space-y-1">
                <p className="text-sm font-medium text-foreground">
                    {i18n.t('artifactsUi.fileIsLarge')}
                    {size ? ` (${formatBytes(size)})` : ''}
                </p>
                <p className="text-xs">{i18n.t('artifactsUi.largeFileHint')}</p>
            </div>
            <button
                type="button"
                onClick={onPreviewAnyway}
                className="rounded-md border border-border px-3 py-1.5 text-xs text-foreground transition-colors hover:bg-muted"
            >
                {i18n.t('artifactsUi.previewAnyway')}
            </button>
        </div>
    );
}

export const FilePreview = memo(function FilePreview({
    explorerCollapsed,
    onExpandExplorer,
}: { explorerCollapsed?: boolean; onExpandExplorer?: () => void } = {}) {
    const {
        selectedFilePath,
        selectedFileRevision,
        presentationProgress,
        isGenerating,
        selectedFileContent,
        selectedFileLanguage,
        isLoadingFileContent,
        selectedFileSize,
        selectedFileTooLarge,
        selectedFileTruncated,
        loadSelectedFileAnyway,
        closeFile,
        streamingFiles,
        workspacePath,
        workspaceId,
        isExternalFile,
        selectedFileMissing,
        setExplorerCollapsed,
        revealPath,
        startPreview,
        setActiveTab,
    } = useArtifactWorkspaceContext();
    const { effectiveTheme } = useTheme();
    const { platform } = usePlatformContext();
    // Where the open file lives on disk, for "Reveal in Finder": external
    // files are already absolute, workspace files are relative to its root.
    const revealTarget = selectedFilePath ? (isExternalFile ? selectedFilePath : workspacePath ? `${workspacePath}/${selectedFilePath}` : null) : null;

    // State for markdown preview mode
    const [showMarkdownPreview, setShowMarkdownPreview] = useState(true);
    // Soft wrap for the source view (Margma: 右侧栏看文件怎么自动换行). A
    // per-viewer habit like VS Code's Alt+Z, remembered across files and
    // launches; off by default so long lines keep their shape.
    const [wordWrap, setWordWrap] = useState(readFileWordWrap);
    const toggleWordWrap = useCallback(() => {
        setWordWrap(prev => {
            writeFileWordWrap(!prev);
            return !prev;
        });
    }, []);
    // Edit mode for markdown Alma wrote: a document you are reading is a
    // document you should be able to correct in place, without going back
    // through the model or opening another editor.
    const [isEditing, setIsEditing] = useState(false);
    const [draft, setDraft] = useState('');
    const [isSaving, setIsSaving] = useState(false);
    const [saveError, setSaveError] = useState<string | null>(null);
    // Leaving the file (or a new write landing) abandons an edit rather than
    // silently carrying one file's text onto another.
    useEffect(() => {
        setIsEditing(false);
        setDraft('');
        setSaveError(null);
    }, [selectedFilePath]);

    const beginEdit = useCallback(() => {
        setDraft(displayContentRef.current || '');
        setSaveError(null);
        setIsEditing(true);
    }, []);

    const saveDraft = useCallback(async () => {
        if (!selectedFilePath || isSaving) return;
        // External files (agent outputs outside the workspace) have no
        // workspace-scoped write route; say so rather than failing silently.
        if (isExternalFile || !workspaceId) {
            setSaveError(i18n.t('artifactsUi.editNotSupportedHere'));
            return;
        }
        setIsSaving(true);
        setSaveError(null);
        try {
            await workspaceApiClient.saveWorkspaceFileContent(workspaceId, selectedFilePath, draft);
            setIsEditing(false);
        } catch (err) {
            setSaveError(err instanceof Error ? err.message : String(err));
        } finally {
            setIsSaving(false);
        }
    }, [draft, isExternalFile, isSaving, selectedFilePath, workspaceId]);

    // Check if current file is markdown
    const isMarkdown = useMemo(() => {
        return selectedFilePath ? isMarkdownFile(selectedFilePath) : false;
    }, [selectedFilePath]);

    // Determine file type
    const fileTypeInfo = useMemo(() => {
        if (!selectedFilePath) return null;
        return getFileTypeInfo(selectedFilePath);
    }, [selectedFilePath]);

    // Check if we need binary preview
    const needsBinaryPreview = fileTypeInfo && isBinaryFileType(fileTypeInfo.type);

    // Generate binary URL if needed
    const [binaryUrl, setBinaryUrl] = useState<string | null>(null);
    useEffect(() => {
        if (!needsBinaryPreview || !selectedFilePath || (!isExternalFile && !workspaceId)) {
            setBinaryUrl(null);
            return;
        }

        // Clear old URL immediately to prevent showing stale content
        setBinaryUrl(null);
        const urlPromise = isExternalFile
            ? workspaceApiClient.getExternalFileUrl(selectedFilePath)
            : workspaceApiClient.getBinaryFileUrl(workspaceId!, selectedFilePath);
        urlPromise.then(setBinaryUrl);
    }, [needsBinaryPreview, workspaceId, selectedFilePath, isExternalFile]);

    // Check if the selected file is a streaming file
    const streamingFile = useMemo(() => {
        if (!selectedFilePath) return null;
        return streamingFiles.find(sf => {
            // Check both absolute and relative paths
            if (sf.filePath === selectedFilePath) return true;
            if (workspacePath && sf.filePath.startsWith(workspacePath)) {
                const relativePath = sf.filePath.slice(workspacePath.length).replace(/^\//, '');
                return relativePath === selectedFilePath;
            }
            return false;
        });
    }, [selectedFilePath, streamingFiles, workspacePath]);

    // Determine the content and language to display
    const rawContent = streamingFile ? streamingFile.content : selectedFileContent;
    const displayLanguage = streamingFile ? getLanguageFromPath(streamingFile.filePath) : selectedFileLanguage || 'plaintext';
    const isStreaming = streamingFile?.isStreaming ?? false;

    // Use deferred value for content ONLY when not streaming
    // During streaming, we need immediate content updates to show progress
    // Using deferred value during streaming causes isStreaming and content to become out of sync,
    // which leads to flickering between highlighted and plain text states
    const deferredContent = useDeferredValue(rawContent);
    const displayContent = isStreaming ? rawContent : deferredContent;
    // beginEdit seeds the draft from whatever is on screen right now.
    const displayContentRef = useRef(displayContent);
    displayContentRef.current = displayContent;

    // No file selected
    if (!selectedFilePath) {
        return (
            <div className="h-full flex flex-col items-center justify-center text-muted-foreground">
                <FileCode className="size-12 mb-2 opacity-50" />
                <p className="text-sm">{i18n.t('artifactsUi.noFileSelected')}</p>
            </div>
        );
    }

    // Loading and empty text files render below the file-path header instead of
    // replacing the whole panel — the header holds the expand-explorer button,
    // which must stay reachable when the explorer is collapsed (otherwise the
    // file tree can never be reopened from these states).
    const isLoadingTextFile = isLoadingFileContent && !streamingFile && !needsBinaryPreview;
    // The file was withheld because it exceeds the preview limit. Binary previews stream
    // their bytes over a URL, so this guard only applies to the text-rendering path.
    const isTooLargeTextFile = selectedFileTooLarge && !streamingFile && !needsBinaryPreview;
    const isEmptyTextFile = !isLoadingTextFile && !isTooLargeTextFile && !needsBinaryPreview && !displayContent && !streamingFile;

    const isDark = effectiveTheme === 'dark';
    // The wrap toggle only means something while the highlighted source is on screen.
    const showsSource =
        !isLoadingTextFile &&
        !isTooLargeTextFile &&
        !isEmptyTextFile &&
        !isEditing &&
        !(isMarkdown && showMarkdownPreview && !isStreaming) &&
        (!needsBinaryPreview || fileTypeInfo?.type === 'text');

    // Render appropriate preview based on file type
    const renderPreview = () => {
        // For text files, use ShikiHighlighter
        if (!needsBinaryPreview || fileTypeInfo?.type === 'text') {
            return (
                <ShikiHighlighter
                    content={displayContent || ''}
                    language={displayLanguage}
                    isDark={isDark}
                    isStreaming={isStreaming}
                    filePath={selectedFilePath || ''}
                    wordWrap={wordWrap}
                    onToggleWordWrap={toggleWordWrap}
                />
            );
        }

        // For binary files, we need the URL
        if (!binaryUrl) {
            return <LoadingFallback />;
        }

        switch (fileTypeInfo?.type) {
            case 'image':
                return <ImagePreview src={binaryUrl} filePath={selectedFilePath} />;
            case 'pdf':
                return <PdfPreview src={binaryUrl} filePath={selectedFilePath} />;
            case 'docx':
                return <DocxPreview src={binaryUrl} filePath={selectedFilePath} />;
            case 'excel':
                return <ExcelPreview src={binaryUrl} filePath={selectedFilePath} />;
            case 'pptx':
                return (
                    <PptxPreview
                        src={binaryUrl}
                        filePath={selectedFilePath}
                        workspaceId={workspaceId ?? undefined}
                        isExternal={isExternalFile}
                        revision={selectedFileRevision}
                        progress={presentationProgress?.outputPath === selectedFilePath ? presentationProgress : null}
                        isGenerating={isGenerating}
                    />
                );
            case 'zip':
                return <ZipPreview src={binaryUrl} filePath={selectedFilePath} />;
            case 'video':
                return <VideoPreview src={binaryUrl} filePath={selectedFilePath} mimeType={fileTypeInfo?.mimeType || 'video/mp4'} />;
            case 'audio':
                return <AudioPreview src={binaryUrl} filePath={selectedFilePath} mimeType={fileTypeInfo?.mimeType || 'audio/mpeg'} />;
            case 'unsupported':
                return <UnsupportedPreview filePath={selectedFilePath} extension={fileTypeInfo?.extension || ''} />;
            default:
                return (
                    <ShikiHighlighter
                        content={displayContent || ''}
                        language={displayLanguage}
                        isDark={isDark}
                        isStreaming={isStreaming}
                        filePath={selectedFilePath || ''}
                        wordWrap={wordWrap}
                        onToggleWordWrap={toggleWordWrap}
                    />
                );
        }
    };

    return (
        <div className="h-full w-full flex flex-col">
            {/* File path header */}
            <div className={cn('flex h-8 shrink-0 items-center gap-2 border-b border-border bg-muted/30 px-3', isStreaming && 'bg-primary/5')}>
                {explorerCollapsed && onExpandExplorer && (
                    <button
                        type="button"
                        onClick={onExpandExplorer}
                        title={i18n.t('artifactsUi.showExplorer')}
                        className="flex size-5 shrink-0 items-center justify-center rounded text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                    >
                        <PanelLeftOpen className="size-3.5" />
                    </button>
                )}
                <span className="text-xs font-mono text-muted-foreground flex-1 truncate">{selectedFilePath}</span>
                {isStreaming && (
                    <span className="flex shrink-0 items-center gap-1 whitespace-nowrap text-[10px] text-primary">
                        <PenLine className="size-3 animate-pulse" />
                        {i18n.t('artifactsUi.writing')}
                    </span>
                )}
                {/* The agent can work on files anywhere on disk, and the result
                    arrives here looking exactly like a project file — same card,
                    same preview, same Changes panel. What it is NOT is part of
                    this project: it will not appear under `@`, and it has no
                    workspace write route, which is why the Edit button is
                    missing. Saying so beats leaving the reader to infer it from
                    a button that isn't there. */}
                {isExternalFile && (
                    <Tooltip>
                        <TooltipTrigger asChild>
                            <span className="flex shrink-0 items-center gap-1 whitespace-nowrap rounded-full border border-border/60 px-1.5 py-0.5 text-[10px] text-muted-foreground">
                                <ExternalLinkIcon className="size-2.5" />
                                {i18n.t('artifactsUi.externalFile')}
                            </span>
                        </TooltipTrigger>
                        <TooltipContent side="bottom" className="max-w-[260px] text-xs">
                            {i18n.t('artifactsUi.externalFileHint')}
                        </TooltipContent>
                    </Tooltip>
                )}
                {/* Markdown preview toggle. The path is the only thing here
                    that may give way: CJK labels break between any two
                    characters, so a squeezed 预览 would stand up as two lines
                    (Been, Windows) unless the controls refuse to shrink. */}
                {isMarkdown && !isStreaming && !selectedFileMissing && (
                    <div className="flex shrink-0 items-center whitespace-nowrap border border-border rounded-md overflow-hidden">
                        <button
                            type="button"
                            onClick={() => setShowMarkdownPreview(true)}
                            className={cn(
                                'flex items-center gap-1 px-2 py-0.5 text-xs transition-colors',
                                showMarkdownPreview ? 'bg-muted text-foreground' : 'text-muted-foreground hover:text-foreground hover:bg-muted/50'
                            )}
                        >
                            <Eye className="size-3" />
                            {i18n.t('artifactsUi.preview')}
                        </button>
                        <button
                            type="button"
                            onClick={() => setShowMarkdownPreview(false)}
                            className={cn(
                                'flex items-center gap-1 px-2 py-0.5 text-xs transition-colors',
                                !showMarkdownPreview ? 'bg-muted text-foreground' : 'text-muted-foreground hover:text-foreground hover:bg-muted/50'
                            )}
                        >
                            <Code className="size-3" />
                            {i18n.t('artifactsUi.code')}
                        </button>
                    </div>
                )}

                {/* Edit / save. Only for markdown that lives in the workspace:
                    an external file has no workspace-scoped write route, and a
                    file still being written must not be edited underneath the
                    writer. */}
                {isMarkdown &&
                    !isStreaming &&
                    !isExternalFile &&
                    !selectedFileMissing &&
                    workspaceId &&
                    (isEditing ? (
                        <div className="flex shrink-0 items-center gap-1 whitespace-nowrap">
                            {saveError && <span className="max-w-[220px] truncate text-[11px] text-destructive">{saveError}</span>}
                            <button
                                type="button"
                                onClick={() => {
                                    setIsEditing(false);
                                    setSaveError(null);
                                }}
                                className="rounded-md px-2 py-0.5 text-xs text-muted-foreground transition-colors hover:bg-muted/50 hover:text-foreground"
                            >
                                {i18n.t('common.cancel')}
                            </button>
                            <button
                                type="button"
                                onClick={() => void saveDraft()}
                                disabled={isSaving}
                                className="flex items-center gap-1 rounded-md bg-primary/15 px-2 py-0.5 text-xs text-primary transition-colors hover:bg-primary/25 disabled:opacity-60"
                            >
                                {isSaving ? <Loader2 className="size-3 animate-spin" /> : <Save className="size-3" />}
                                {i18n.t('artifactsUi.save')}
                            </button>
                        </div>
                    ) : (
                        <button
                            type="button"
                            onClick={beginEdit}
                            className="flex shrink-0 items-center gap-1 whitespace-nowrap rounded-md border border-border px-2 py-0.5 text-xs text-muted-foreground transition-colors hover:bg-muted/50 hover:text-foreground"
                            title={i18n.t('artifactsUi.editFile')}
                        >
                            <Pencil className="size-3" />
                            {i18n.t('artifactsUi.edit')}
                        </button>
                    ))}
                {selectedFilePath && !isExternalFile && !isEditing && !selectedFileMissing && (
                    <button
                        type="button"
                        onClick={() => revealPath(selectedFilePath)}
                        title={i18n.t('artifactsUi.locateInExplorer')}
                        className="flex size-5 shrink-0 items-center justify-center rounded text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                    >
                        <LocateFixed className="size-3.5" />
                    </button>
                )}
                {showsSource && (
                    <button
                        type="button"
                        onClick={toggleWordWrap}
                        aria-pressed={wordWrap}
                        title={`${i18n.t('settings.ui.wordWrap')} (${platform === 'darwin' ? '⌥Z' : 'Alt+Z'})`}
                        className={cn(
                            'flex size-5 shrink-0 items-center justify-center rounded transition-colors hover:bg-muted hover:text-foreground',
                            wordWrap ? 'bg-muted text-foreground' : 'text-muted-foreground'
                        )}
                    >
                        <WrapText className="size-3.5" />
                    </button>
                )}
                {/* A page Alma wrote is meant to be looked at, not read as
                    source: serve its folder and open it in the dock browser. */}
                {selectedFilePath &&
                    !isExternalFile &&
                    workspaceId &&
                    /\.html?$/i.test(selectedFilePath) &&
                    !isStreaming &&
                    !isEditing &&
                    !selectedFileMissing && (
                        <button
                            type="button"
                            onClick={() => {
                                setActiveTab('preview');
                                void startPreview(selectedFilePath, { staticOnly: true });
                            }}
                            title={i18n.t('artifactsUi.openInBuiltInBrowser')}
                            className="flex size-5 shrink-0 items-center justify-center rounded text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                        >
                            <Globe className="size-3.5" />
                        </button>
                    )}
                {revealTarget && !isEditing && !selectedFileMissing && (
                    <button
                        type="button"
                        onClick={() => void window.systemFile?.showItemInFolder(revealTarget)}
                        title={platform === 'darwin' ? i18n.t('fileExplorer.contextMenu.revealInFinder') : i18n.t('fileExplorer.contextMenu.revealInExplorer')}
                        className="flex size-5 shrink-0 items-center justify-center rounded text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                    >
                        <FolderOpen className="size-3.5" />
                    </button>
                )}
                {/* The only way out of a preview. Switching tabs or closing the
                    sidebar keeps the file (coming back to it is the point); a
                    file that's being edited is left to Cancel / Save first. */}
                {!isEditing && (
                    <button
                        type="button"
                        onClick={closeFile}
                        title={i18n.t('artifactsUi.closeFile')}
                        className="flex size-5 shrink-0 items-center justify-center rounded text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                    >
                        <X className="size-3.5" />
                    </button>
                )}
            </div>

            {/* Truncated notice: only the leading slice of a large file was loaded. */}
            {selectedFileTruncated && !isTooLargeTextFile && (
                <div className="shrink-0 border-b border-border bg-amber-500/10 px-3 py-1.5 text-[11px] text-amber-600 dark:text-amber-400">
                    {selectedFileSize
                        ? i18n.t('artifactsUi.truncatedNoticeOfTotal', { shown: formatBytes(5 * 1024 * 1024), total: formatBytes(selectedFileSize) })
                        : i18n.t('artifactsUi.truncatedNotice', { shown: formatBytes(5 * 1024 * 1024) })}
                </div>
            )}

            {/* Content */}
            <div className="flex-1 overflow-auto">
                {selectedFileMissing && !isStreaming ? (
                    <div className="flex h-full flex-col items-center justify-center gap-1.5 px-8 text-center">
                        <FileX className="mb-1.5 size-8 text-muted-foreground/50" strokeWidth={1.5} />
                        <p className="text-[13px] font-medium text-foreground/85">{i18n.t('artifactsUi.missingFileTitle')}</p>
                        <p className="max-w-[280px] text-xs leading-relaxed text-muted-foreground">{i18n.t('artifactsUi.missingFileHint')}</p>
                        <Button
                            variant="outline"
                            size="sm"
                            className="mt-2.5"
                            onClick={() => {
                                closeFile();
                                setExplorerCollapsed(false);
                            }}
                        >
                            {i18n.t('artifactsUi.missingFileShowFiles')}
                        </Button>
                    </div>
                ) : isLoadingTextFile ? (
                    <LoadingFallback />
                ) : isTooLargeTextFile ? (
                    <LargeFileWarning size={selectedFileSize} onPreviewAnyway={loadSelectedFileAnyway} />
                ) : isEmptyTextFile ? (
                    <div className="h-full flex flex-col items-center justify-center text-muted-foreground">
                        <FileCode className="size-12 mb-2 opacity-50" />
                        <p className="text-sm">{i18n.t('artifactsUi.noContent')}</p>
                    </div>
                ) : (
                    <Suspense fallback={<LoadingFallback />}>
                        {isEditing ? (
                            <textarea
                                value={draft}
                                onChange={e => setDraft(e.target.value)}
                                onKeyDown={e => {
                                    // Cmd/Ctrl+S saves, Escape abandons — the two
                                    // reflexes anyone editing text already has.
                                    if ((e.metaKey || e.ctrlKey) && e.key === 's') {
                                        e.preventDefault();
                                        void saveDraft();
                                    } else if (e.key === 'Escape') {
                                        e.preventDefault();
                                        setIsEditing(false);
                                    }
                                }}
                                spellCheck={false}
                                autoFocus
                                className="h-full w-full resize-none bg-transparent p-4 font-mono text-[13px] leading-[1.5] text-foreground outline-none"
                            />
                        ) : isMarkdown && showMarkdownPreview && !isStreaming ? (
                            <MarkdownPreview content={displayContent || ''} filePath={selectedFilePath} />
                        ) : (
                            renderPreview()
                        )}
                    </Suspense>
                )}
            </div>
        </div>
    );
});

const LINE_HEIGHT = 19.5; // line-height: 1.5 * font-size: 13px

const FILE_WORD_WRAP_KEY = 'alma.filePreview.wordWrap';

function readFileWordWrap(): boolean {
    try {
        return localStorage.getItem(FILE_WORD_WRAP_KEY) === '1';
    } catch {
        // Storage unavailable: fall back to the unwrapped default.
        return false;
    }
}

function writeFileWordWrap(on: boolean) {
    try {
        localStorage.setItem(FILE_WORD_WRAP_KEY, on ? '1' : '0');
    } catch {
        // Storage unavailable: the toggle still works for this session.
    }
}

// Selection popup state
interface SelectionPopup {
    x: number;
    y: number;
    // Whether the popup renders above or below the cursor. Flipped to 'below' when the
    // selection is near the top of the viewport so the popup isn't clipped by the scroll
    // container's top edge (which reads as it hiding behind the file-path header).
    placement: 'above' | 'below';
    text: string;
    // The rendered-markdown preview offers 「翻译」 when the selection reads in another script.
    translatable?: boolean;
    // Source line range when it can be determined. The code viewer always knows it;
    // the rendered-markdown preview only when the selected text can be located in
    // the source, so the popup omits the L-label otherwise.
    startLine?: number;
    endLine?: number;
}

// One segment of the popup: the same button the chat's selection toolbar
// (SelectionReferenceToolbar) draws, so a passage picked in a document and one
// picked in a message get the same strip (Been: 侧边栏文件内的文本引用风格跟正文的不一致).
const POPUP_BUTTON = cn('flex items-center gap-1.5 px-2 py-1 transition-colors first:rounded-l-md last:rounded-r-md hover:bg-muted disabled:opacity-60');

/**
 * The two actions a selection in a document shares with a selection in a message
 * (Been: the file preview had 引用 but not 加入参考 / 快捷提问): the passage goes on
 * the temporary reference tray, or out as a one-off question with the passage
 * quoted under it — plus the file it came from, which a message selection has
 * no need to say.
 */
function useFileSelectionActions() {
    const { settings } = useSettings();
    const actions = useMemo(() => normalizeSelectionActions(settings?.chat?.selectionActions), [settings?.chat?.selectionActions]);
    const addScratch = useAddScratchReference();
    const setPendingSend = useSetAtom(pendingComposerSendAtom);
    const scratch = useCallback(
        (popup: SelectionPopup) => {
            void addScratch({ kind: 'text', payload: { text: popup.text } });
        },
        [addScratch]
    );
    const quickAsk = useCallback(
        (prompt: string, popup: SelectionPopup, filePath: string | null) => {
            const where = filePath
                ? popup.startLine !== undefined
                    ? `${filePath}:${popup.startLine}${popup.endLine !== undefined && popup.endLine !== popup.startLine ? `-${popup.endLine}` : ''}`
                    : filePath
                : null;
            setPendingSend(makeComposerSend(where ? `${quickAskMessage(prompt, popup.text)}\n\n— ${where}` : quickAskMessage(prompt, popup.text)));
        },
        [setPendingSend]
    );
    return { actions, scratch, quickAsk };
}

// The floating "Quote" action shown over a text selection, shared by the code viewer
// and the rendered-markdown preview so the two surfaces look and behave identically.
function QuotePopup({
    popup,
    onQuote,
    onScratch,
    onTranslate,
    translating,
    actions,
    onAction,
}: {
    popup: SelectionPopup;
    onQuote: () => void;
    /** 「加入参考」: the passage goes on the temporary reference tray (same as the chat toolbar). */
    onScratch?: () => void;
    onTranslate?: () => void;
    translating?: boolean;
    /** The user's quick-ask actions from Settings › Chat, as the chat toolbar shows them. */
    actions?: SelectionAction[];
    onAction?: (prompt: string) => void;
}) {
    const ref = useRef<HTMLDivElement>(null);
    // Keep the popup inside its scroll container: a selection that ends near the right
    // edge (narrow preview pane, long line) would otherwise push it out of view and grow
    // a horizontal scrollbar. Measured after layout since the label width is locale-bound.
    const [shiftX, setShiftX] = useState(0);
    // A narrow pane (file tree open, half-width dock) can be narrower than the row of
    // actions; rather than clip the last ones, cap the popup at the pane and let the
    // actions wrap onto a second row.
    const [maxWidth, setMaxWidth] = useState<number | undefined>(undefined);
    // Measured so an 'above' popup grows upward when it wraps instead of onto the selection.
    const [height, setHeight] = useState(28);
    useLayoutEffect(() => {
        const el = ref.current;
        const parent = el?.offsetParent as HTMLElement | null;
        if (!el || !parent) return;
        const cap = parent.clientWidth - 16;
        setMaxWidth(cap > 0 ? cap : undefined);
        setHeight(el.offsetHeight);
        const overflow = popup.x + 8 + Math.min(el.offsetWidth, cap) - (parent.clientWidth - 8);
        setShiftX(overflow > 0 ? -overflow : 0);
        // The 「翻译中…」 label is wider than 「翻译」, so re-fit when the state flips.
    }, [popup, translating, actions?.length]);
    return (
        <div
            ref={ref}
            data-selection-popup=""
            className={cn(
                'absolute z-50 animate-in fade-in zoom-in-95 duration-150',
                'flex flex-wrap items-stretch divide-x divide-border rounded-md [&>*]:whitespace-nowrap',
                'border border-border bg-popover text-xs font-medium text-popover-foreground shadow-md'
            )}
            style={{
                // Intrinsic width: an absolute box near the pane's right edge would otherwise
                // shrink to the space left of it and stack the actions into a column.
                width: 'max-content',
                maxWidth,
                left: Math.max(8, popup.x + 8 + shiftX),
                top: popup.placement === 'below' ? popup.y + 20 : popup.y - 8 - height,
            }}
        >
            <button type="button" onClick={onQuote} className={POPUP_BUTTON} aria-label={i18n.t('references.actions.quoteSelection')}>
                <Quote size={12} />
                <span>{i18n.t('references.actions.quoteSelection')}</span>
            </button>
            {onScratch && (
                <button type="button" onClick={onScratch} className={POPUP_BUTTON} aria-label={i18n.t('references.scratch.add')}>
                    <Paperclip size={12} />
                    <span>{i18n.t('references.scratch.add')}</span>
                </button>
            )}
            {onTranslate && (
                <button type="button" onClick={onTranslate} disabled={translating} className={POPUP_BUTTON} aria-label={i18n.t('translate.action')}>
                    {translating ? <Loader2 size={12} className="animate-spin" /> : <Languages size={12} />}
                    <span>{translating ? i18n.t('translate.busy') : i18n.t('translate.action')}</span>
                </button>
            )}
            {onAction &&
                actions?.map(action => (
                    <button key={action.label} type="button" onClick={() => onAction(action.prompt)} className={POPUP_BUTTON}>
                        <MessageSquareQuote size={12} />
                        <span>{action.label}</span>
                    </button>
                ))}
            {popup.startLine !== undefined && (
                <span className="flex items-center px-2 font-mono text-[10px] font-normal text-muted-foreground">
                    L{popup.startLine}
                    {popup.endLine !== undefined && popup.endLine !== popup.startLine && `-${popup.endLine}`}
                </span>
            )}
        </div>
    );
}

// Popup placement shared by both surfaces: above the cursor unless the selection ends
// near the top of the scroll container, where an "above" popup would be clipped by its
// edge and read as hiding behind the file-path header.
const POPUP_ABOVE_REACH = 48;

// Best-effort mapping of rendered-markdown selection text back to source lines. The
// rendered text drops markup (`**bold**`, `# `, list bullets…), so we look for the first
// and last non-empty selected lines as substrings of the source; a miss just leaves the
// range undefined — the quote is still valid, only the L-label goes away.
// Reduce a markdown source line to roughly the text the renderer paints: no heading
// marks, list bullets, emphasis/code delimiters or link targets, whitespace collapsed.
function plainMarkdownLine(line: string): string {
    return line
        .replace(/^\s{0,3}(?:#{1,6}\s+|>\s?|(?:[-*+]|\d+[.)])\s+(?:\[[ xX]\]\s+)?)/, '')
        .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
        .replace(/[*_`~]/g, '')
        .replace(/\s+/g, ' ')
        .trim();
}

function locateMarkdownSelection(source: string, selected: string): { startLine?: number; endLine?: number } {
    const pieces = selected
        .split('\n')
        .map(line => line.replace(/\s+/g, ' ').trim())
        .filter(Boolean);
    if (pieces.length === 0) return {};
    const lines = source.split('\n').map(plainMarkdownLine);
    const findFrom = (needle: string, from: number): number => {
        for (let i = from; i < lines.length; i += 1) {
            if (lines[i].includes(needle)) return i;
        }
        return -1;
    };
    const start = findFrom(pieces[0], 0);
    if (start === -1) return {};
    const last = pieces[pieces.length - 1];
    const end = pieces.length === 1 ? start : findFrom(last, start);
    return { startLine: start + 1, endLine: (end === -1 ? start : end) + 1 };
}

// A document on disk is complete and written for a Markdown editor, so `$x$` is math
// (as in Typora, Obsidian, VS Code) — unlike chat, where it is a user setting because
// prose there mentions prices — and no "incomplete stream" repair should run on it.
const documentRemarkPlugins = Object.entries(defaultRemarkPlugins).map(([key, plugin]) =>
    key === 'math' ? ([remarkMath, { singleDollarTextMath: true }] as const) : withGfmOptions(key, plugin)
) as Parameters<typeof Streamdown>[0]['remarkPlugins'];

// Rendered markdown with the same select-to-quote affordance as the code viewer. The
// preview used to be a bare Streamdown: selecting text there did nothing, and the only way
// to quote a paragraph of a README was to flip back to source. (Discord report.)
function MarkdownPreview({ content, filePath }: { content: string; filePath: string | null }) {
    const containerRef = useRef<HTMLDivElement>(null);
    const [selectionPopup, setSelectionPopup] = useState<SelectionPopup | null>(null);
    const setFileQuote = useSetAtom(fileQuoteAtom);
    const mathContent = useMemo(() => normalizeMarkdownMath(content), [content]);

    useEffect(() => {
        setSelectionPopup(null);
    }, [content, filePath]);

    const handleMouseUp = useCallback(
        (e: React.MouseEvent) => {
            // A click on the popup's own buttons is not a new selection.
            if ((e.target as Element | null)?.closest?.('[data-selection-popup]')) return;
            const container = containerRef.current;
            const selection = window.getSelection();
            if (!container || !selection || selection.isCollapsed || selection.rangeCount === 0) {
                setSelectionPopup(null);
                return;
            }
            const range = selection.getRangeAt(0);
            if (!container.contains(range.commonAncestorContainer)) {
                setSelectionPopup(null);
                return;
            }
            const text = selection.toString();
            if (!text.trim()) {
                setSelectionPopup(null);
                return;
            }
            const containerRect = container.getBoundingClientRect();
            const viewportY = e.clientY - containerRect.top;
            setSelectionPopup({
                x: e.clientX - containerRect.left,
                y: viewportY + container.scrollTop,
                placement: viewportY < POPUP_ABOVE_REACH ? 'below' : 'above',
                text,
                translatable: offersTranslation(text, range),
                ...locateMarkdownSelection(content, text),
            });
        },
        [content]
    );

    const handleQuote = useCallback(() => {
        if (!selectionPopup || !filePath) return;
        setFileQuote({
            filePath,
            content: selectionPopup.text,
            startLine: selectionPopup.startLine,
            endLine: selectionPopup.endLine,
        });
        window.getSelection()?.removeAllRanges();
        setSelectionPopup(null);
    }, [selectionPopup, filePath, setFileQuote]);

    const { actions, scratch, quickAsk } = useFileSelectionActions();
    const handleScratch = useCallback(() => {
        if (!selectionPopup) return;
        scratch(selectionPopup);
        window.getSelection()?.removeAllRanges();
        setSelectionPopup(null);
    }, [selectionPopup, scratch]);
    const handleAction = useCallback(
        (prompt: string) => {
            if (!selectionPopup) return;
            quickAsk(prompt, selectionPopup, filePath);
            window.getSelection()?.removeAllRanges();
            setSelectionPopup(null);
        },
        [selectionPopup, filePath, quickAsk]
    );

    // 「翻译」 on a rendered document: the passage reads in the UI language where
    // it stands until clicked; the popup stays put, spinning, while the model works.
    const { busy: translating, translateRange } = useInlineTranslate();
    const handleTranslate = useCallback(() => {
        const selection = window.getSelection();
        if (!selection || selection.rangeCount === 0) return;
        const range = selection.getRangeAt(0).cloneRange();
        selection.removeAllRanges();
        void translateRange(range).finally(() => setSelectionPopup(null));
    }, [translateRange]);

    // Clear popup when clicking elsewhere
    useEffect(() => {
        if (!selectionPopup) return;
        const handleClickOutside = (e: MouseEvent) => {
            if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
                setSelectionPopup(null);
            }
        };
        document.addEventListener('mousedown', handleClickOutside);
        return () => document.removeEventListener('mousedown', handleClickOutside);
    }, [selectionPopup]);

    return (
        <OverflowContainer ref={containerRef} className="relative h-full" onMouseUp={handleMouseUp}>
            <div className="p-4">
                <Streamdown
                    className="[&>*:first-child]:mt-0 [&>*:last-child]:mb-0"
                    components={{ a: ExternalLink }}
                    remarkPlugins={documentRemarkPlugins}
                    parseIncompleteMarkdown={false}
                >
                    {mathContent}
                </Streamdown>
            </div>
            {selectionPopup && (
                <QuotePopup
                    popup={selectionPopup}
                    onQuote={handleQuote}
                    onScratch={handleScratch}
                    onTranslate={selectionPopup.translatable ? handleTranslate : undefined}
                    translating={translating}
                    actions={actions}
                    onAction={handleAction}
                />
            )}
        </OverflowContainer>
    );
}

// Shiki-based syntax highlighter with virtual scrolling for better performance
interface ShikiHighlighterProps {
    content: string;
    language: string;
    isDark: boolean;
    isStreaming?: boolean;
    filePath?: string;
    wordWrap?: boolean;
    onToggleWordWrap?: () => void;
}

// Parse Shiki HTML output to extract individual line HTML
function parseShikiLines(html: string): string[] {
    // Extract the content inside <code>...</code>
    const codeMatch = html.match(/<code[^>]*>([\s\S]*?)<\/code>/);
    if (!codeMatch) return [];

    const codeContent = codeMatch[1];

    // Find all line span start positions
    const lineStartRegex = /<span class="line"[^>]*>/g;
    let match;
    const starts: number[] = [];

    while ((match = lineStartRegex.exec(codeContent)) !== null) {
        starts.push(match.index);
    }

    // Extract each line by slicing between start positions
    const lines: string[] = [];
    for (let i = 0; i < starts.length; i++) {
        const start = starts[i];
        const end = i + 1 < starts.length ? starts[i + 1] : codeContent.length;
        let line = codeContent.slice(start, end).trim();
        // Ensure the line ends with </span> (trim any trailing whitespace/newlines)
        if (!line.endsWith('</span>')) {
            const lastSpanClose = line.lastIndexOf('</span>');
            if (lastSpanClose !== -1) {
                line = line.slice(0, lastSpanClose + 7);
            }
        }
        lines.push(line);
    }

    return lines;
}

const HIGHLIGHT_THROTTLE_MS = 300; // Throttle interval for streaming highlighting

const ShikiHighlighter = memo(
    function ShikiHighlighter({ content, language, isDark, isStreaming, filePath, wordWrap = false, onToggleWordWrap }: ShikiHighlighterProps) {
        const [highlightedLines, setHighlightedLines] = useState<string[]>([]);
        const [highlightedContent, setHighlightedContent] = useState<string>(''); // Track which content was highlighted
        const scrollContainerRef = useRef<HTMLDivElement>(null);
        const contentWrapperRef = useRef<HTMLDivElement>(null);
        const userHasScrolledRef = useRef(false);
        const lastHighlightTimeRef = useRef(0);
        const pendingHighlightRef = useRef<ReturnType<typeof setTimeout> | null>(null);

        // Selection popup state
        const [selectionPopup, setSelectionPopup] = useState<SelectionPopup | null>(null);
        const setFileQuote = useSetAtom(fileQuoteAtom);

        // Raw lines for display (always up-to-date)
        const rawLines = useMemo(() => content.split('\n'), [content]);

        // Handle text selection
        const handleMouseUp = useCallback(
            (e: React.MouseEvent) => {
                const selection = window.getSelection();
                if (!selection || selection.isCollapsed || !scrollContainerRef.current) {
                    setSelectionPopup(null);
                    return;
                }

                // Get container rect for positioning
                const containerRect = scrollContainerRef.current.getBoundingClientRect();

                // Calculate line numbers from selection
                const range = selection.getRangeAt(0);
                const startContainer = range.startContainer;
                const endContainer = range.endContainer;

                // Walk up to find the line wrapper element
                const findLineNumber = (node: Node): number | null => {
                    let current: Node | null = node;
                    while (current && current !== scrollContainerRef.current) {
                        if (current instanceof HTMLElement) {
                            const lineAttr = current.getAttribute('data-line');
                            if (lineAttr) return parseInt(lineAttr, 10);
                        }
                        current = current.parentNode;
                    }
                    return null;
                };

                let startLine = findLineNumber(startContainer);
                let endLine = findLineNumber(endContainer);

                // Extract only code content (excluding line numbers)
                // by getting text from each line's content element
                let selectedText = '';
                if (startLine !== null && endLine !== null) {
                    const lines: string[] = [];
                    for (let lineNum = startLine; lineNum <= endLine; lineNum++) {
                        const lineElement = scrollContainerRef.current.querySelector(`[data-line="${lineNum}"]`);
                        if (lineElement) {
                            // Get the second span (code content), not the first one (line number)
                            const contentSpan = lineElement.querySelector('span.flex-1');
                            if (contentSpan) {
                                lines.push(contentSpan.textContent || '');
                            }
                        }
                    }
                    selectedText = lines.join('\n').trim();
                } else {
                    // Fallback to selection.toString() but try to filter out line numbers
                    selectedText = selection.toString().trim();
                    // Estimate line numbers from content
                    const textBeforeSelection = content.slice(0, content.indexOf(selectedText.split('\n')[0]));
                    startLine = textBeforeSelection.split('\n').length;
                    endLine = startLine + selectedText.split('\n').length - 1;
                }

                if (!selectedText) {
                    setSelectionPopup(null);
                    return;
                }

                // Position popup near mouse cursor
                const mouseX = e.clientX - containerRect.left;
                const mouseY = e.clientY - containerRect.top + scrollContainerRef.current.scrollTop;

                // How far above the cursor the popup reaches (offset in render + its height).
                // If the cursor is closer than this to the top of the visible viewport, the
                // popup would be clipped by the scroll container's top edge, so flip it below.
                const viewportY = e.clientY - containerRect.top;
                const placement: 'above' | 'below' = viewportY < POPUP_ABOVE_REACH ? 'below' : 'above';

                setSelectionPopup({
                    x: mouseX,
                    y: mouseY - 8, // Slightly above cursor
                    placement,
                    text: selectedText,
                    startLine: startLine || 1,
                    endLine: endLine || startLine || 1,
                    // Prose only: a .txt reads like a document, while translating lines of
                    // code would rewrite identifiers (Been: only .md offered 翻译).
                    translatable: language === 'plaintext' && offersTranslation(selectedText, range),
                });
            },
            [content, language]
        );

        // 「翻译」 on a plain-text file, in place and line by line as on a rendered document.
        // Rows are virtualized, so a translated line scrolled out of view comes back original.
        const { busy: translating, translateRange } = useInlineTranslate();
        const handleTranslate = useCallback(() => {
            const selection = window.getSelection();
            if (!selection || selection.rangeCount === 0) return;
            const range = selection.getRangeAt(0).cloneRange();
            selection.removeAllRanges();
            void translateRange(range).finally(() => setSelectionPopup(null));
        }, [translateRange]);

        // Handle quote action
        const handleQuote = useCallback(() => {
            if (!selectionPopup || !filePath) return;

            setFileQuote({
                filePath,
                content: selectionPopup.text,
                startLine: selectionPopup.startLine,
                endLine: selectionPopup.endLine,
            });

            // Clear selection and popup
            window.getSelection()?.removeAllRanges();
            setSelectionPopup(null);
        }, [selectionPopup, filePath, setFileQuote]);

        const { actions, scratch, quickAsk } = useFileSelectionActions();
        const handleScratch = useCallback(() => {
            if (!selectionPopup) return;
            scratch(selectionPopup);
            window.getSelection()?.removeAllRanges();
            setSelectionPopup(null);
        }, [selectionPopup, scratch]);
        const handleAction = useCallback(
            (prompt: string) => {
                if (!selectionPopup) return;
                quickAsk(prompt, selectionPopup, filePath ?? null);
                window.getSelection()?.removeAllRanges();
                setSelectionPopup(null);
            },
            [selectionPopup, filePath, quickAsk]
        );

        // Select-all scoping: a bare Cmd/Ctrl+A selects the entire app document. When the
        // code viewer is focused we instead confine the selection to just the file content.
        // The list is virtualized, so a range only covers the rendered lines — the copy
        // handler below substitutes the full file text so the clipboard still gets everything.
        const selectAllActiveRef = useRef(false);

        const handleKeyDown = useCallback(
            (e: React.KeyboardEvent) => {
                // Alt+Z toggles soft wrap, as in VS Code. Matched on e.code: on macOS
                // Option+Z types 'Ω', so e.key never says 'z'.
                if (e.altKey && !e.metaKey && !e.ctrlKey && !e.shiftKey && e.code === 'KeyZ' && onToggleWordWrap) {
                    e.preventDefault();
                    onToggleWordWrap();
                    return;
                }
                const isSelectAll = (e.metaKey || e.ctrlKey) && !e.altKey && (e.key === 'a' || e.key === 'A');
                if (!isSelectAll) return;
                const wrapper = contentWrapperRef.current;
                const selection = window.getSelection();
                if (!wrapper || !selection) return;
                e.preventDefault();
                const range = document.createRange();
                range.selectNodeContents(wrapper);
                selection.removeAllRanges();
                selection.addRange(range);
                selectAllActiveRef.current = true;
                setSelectionPopup(null);
            },
            [onToggleWordWrap]
        );

        const handleCopy = useCallback(
            (e: React.ClipboardEvent) => {
                if (!selectAllActiveRef.current) return;
                e.preventDefault();
                e.clipboardData.setData('text/plain', content);
            },
            [content]
        );

        // Any new manual selection cancels the whole-file copy override.
        const handleMouseDown = useCallback(() => {
            selectAllActiveRef.current = false;
        }, []);

        // Reset when switching files so a stale flag can't leak the previous file's text.
        useEffect(() => {
            selectAllActiveRef.current = false;
        }, [content]);

        // Clear popup when clicking elsewhere
        useEffect(() => {
            const handleClickOutside = (e: MouseEvent) => {
                if (selectionPopup && scrollContainerRef.current && !scrollContainerRef.current.contains(e.target as Node)) {
                    setSelectionPopup(null);
                }
            };

            document.addEventListener('mousedown', handleClickOutside);
            return () => document.removeEventListener('mousedown', handleClickOutside);
        }, [selectionPopup]);

        // Check if highlighted content matches current content (for non-streaming case)
        // During streaming, we allow partial matches
        const isHighlightValid = isStreaming
            ? highlightedContent.length > 0 && content.startsWith(highlightedContent.slice(0, Math.min(100, highlightedContent.length)))
            : highlightedContent === content;

        // Function to run syntax highlighting
        const runHighlight = useCallback(
            (contentToHighlight: string) => {
                highlightCode(contentToHighlight, language, isDark)
                    .then(result => {
                        const parsedLines = parseShikiLines(result);
                        setHighlightedLines(parsedLines);
                        setHighlightedContent(contentToHighlight);
                    })
                    .catch(() => {
                        // Fallback to plain text on error
                        const plainLines = contentToHighlight
                            .split('\n')
                            .map(line => `<span class="line">${line.replace(/</g, '&lt;').replace(/>/g, '&gt;')}</span>`);
                        setHighlightedLines(plainLines);
                        setHighlightedContent(contentToHighlight);
                    });
            },
            [language, isDark]
        );

        // Run syntax highlighting - throttled during streaming
        useEffect(() => {
            if (!content) {
                setHighlightedLines([]);
                return;
            }

            if (isStreaming) {
                // Throttle highlighting during streaming
                const now = Date.now();
                const timeSinceLastHighlight = now - lastHighlightTimeRef.current;

                if (timeSinceLastHighlight >= HIGHLIGHT_THROTTLE_MS) {
                    // Run immediately
                    lastHighlightTimeRef.current = now;
                    runHighlight(content);
                } else {
                    // Schedule for later
                    if (pendingHighlightRef.current) {
                        clearTimeout(pendingHighlightRef.current);
                    }
                    pendingHighlightRef.current = setTimeout(() => {
                        lastHighlightTimeRef.current = Date.now();
                        runHighlight(content);
                        pendingHighlightRef.current = null;
                    }, HIGHLIGHT_THROTTLE_MS - timeSinceLastHighlight);
                }
            } else {
                // Run immediately when not streaming
                runHighlight(content);
            }

            return () => {
                if (pendingHighlightRef.current) {
                    clearTimeout(pendingHighlightRef.current);
                }
            };
        }, [content, isStreaming, runHighlight]);

        // Detect if user has manually scrolled away from bottom
        useEffect(() => {
            const scrollContainer = scrollContainerRef.current;
            if (!scrollContainer) return;

            const handleScroll = () => {
                const { scrollTop, scrollHeight, clientHeight } = scrollContainer;
                const isAtBottom = scrollHeight - scrollTop - clientHeight < 20;
                userHasScrolledRef.current = !isAtBottom;
            };

            scrollContainer.addEventListener('scroll', handleScroll);
            return () => scrollContainer.removeEventListener('scroll', handleScroll);
        }, []);

        // Auto-scroll to bottom during streaming
        useEffect(() => {
            if (!isStreaming || userHasScrolledRef.current || !scrollContainerRef.current) return;

            requestAnimationFrame(() => {
                if (scrollContainerRef.current) {
                    scrollContainerRef.current.scrollTop = scrollContainerRef.current.scrollHeight;
                }
            });
        }, [isStreaming, rawLines.length]);

        const rowVirtualizer = useVirtualizer({
            count: rawLines.length,
            getScrollElement: () => scrollContainerRef.current,
            estimateSize: () => LINE_HEIGHT,
            overscan: 10,
        });

        // Wrapped rows have their own heights; drop the cached sizes whenever
        // wrapping flips so rows are measured (or snap back to one line) at once.
        useLayoutEffect(() => {
            rowVirtualizer.measure();
        }, [wordWrap, rowVirtualizer]);

        if (rawLines.length === 0) {
            return null;
        }

        // Light mode uses more muted color to avoid stark white background
        const bgColor = isDark ? 'color-mix(in srgb, var(--muted) 30%, var(--background))' : 'color-mix(in srgb, var(--muted) 80%, var(--background))';

        return (
            <div
                ref={scrollContainerRef}
                tabIndex={0}
                className="h-full overflow-auto relative outline-none"
                style={{ backgroundColor: bgColor }}
                onMouseUp={handleMouseUp}
                onMouseDown={handleMouseDown}
                onKeyDown={handleKeyDown}
                onCopy={handleCopy}
            >
                <div
                    ref={contentWrapperRef}
                    style={{
                        height: `${rowVirtualizer.getTotalSize()}px`,
                        position: 'relative',
                    }}
                    className={wordWrap ? 'w-full' : 'w-max min-w-full'}
                >
                    {rowVirtualizer.getVirtualItems().map(virtualItem => {
                        const lineIndex = virtualItem.index;
                        // Only use highlighted content if it's valid and the line exists
                        const hasHighlight = isHighlightValid && lineIndex < highlightedLines.length;
                        const isLastLine = lineIndex === rawLines.length - 1;

                        return (
                            <div
                                key={virtualItem.key}
                                data-line={lineIndex + 1}
                                data-index={lineIndex}
                                ref={wordWrap ? rowVirtualizer.measureElement : undefined}
                                className={cn(
                                    'absolute left-0 flex w-full font-mono text-[0.8125rem] leading-[1.5]',
                                    wordWrap ? 'whitespace-pre-wrap [overflow-wrap:anywhere]' : 'whitespace-pre'
                                )}
                                style={{
                                    height: wordWrap ? undefined : `${virtualItem.size}px`,
                                    // Continuation lines keep the unwrapped rows' pitch.
                                    lineHeight: wordWrap ? `${LINE_HEIGHT}px` : undefined,
                                    transform: `translateY(${virtualItem.start}px)`,
                                }}
                            >
                                <span
                                    translate="no"
                                    className="sticky left-0 z-10 flex-shrink-0 min-w-[3rem] pr-4 pl-2 text-right text-muted-foreground/40 select-none"
                                    style={{ backgroundColor: bgColor }}
                                >
                                    {lineIndex + 1}
                                </span>
                                <span className={cn('flex-1 pl-2 pr-4', wordWrap && 'min-w-0')}>
                                    {hasHighlight ? (
                                        <span dangerouslySetInnerHTML={{ __html: highlightedLines[lineIndex] || '' }} />
                                    ) : (
                                        <span>{rawLines[lineIndex]}</span>
                                    )}
                                    {isStreaming && isLastLine && (
                                        <span className="inline-block w-2 h-4 bg-primary animate-pulse rounded-sm ml-0.5 align-middle" />
                                    )}
                                </span>
                            </div>
                        );
                    })}
                </div>

                {selectionPopup && (
                    <QuotePopup
                        popup={selectionPopup}
                        onQuote={handleQuote}
                        onScratch={handleScratch}
                        onTranslate={selectionPopup.translatable ? handleTranslate : undefined}
                        translating={translating}
                        actions={actions}
                        onAction={handleAction}
                    />
                )}
            </div>
        );
    },
    (prevProps, nextProps) => {
        // During streaming, only compare isStreaming flag to avoid expensive re-renders
        if (prevProps.isStreaming && nextProps.isStreaming) {
            return prevProps.content === nextProps.content && prevProps.filePath === nextProps.filePath && prevProps.wordWrap === nextProps.wordWrap;
        }
        return (
            prevProps.content === nextProps.content &&
            prevProps.language === nextProps.language &&
            prevProps.isDark === nextProps.isDark &&
            prevProps.isStreaming === nextProps.isStreaming &&
            prevProps.filePath === nextProps.filePath &&
            prevProps.wordWrap === nextProps.wordWrap &&
            prevProps.onToggleWordWrap === nextProps.onToggleWordWrap
        );
    }
);
