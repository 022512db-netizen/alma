import { memo, useState, useEffect, useMemo, useCallback, useRef } from 'react';
import i18n from '@/lib/i18n';
import { Loader2, FileArchive, Folder, File, ChevronRight, ChevronDown, ArrowLeft, FileQuestion } from 'lucide-react';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { cn } from '@/lib/utils';
import { getFileTypeInfo } from '@/lib/fileTypeUtils';
import { highlightCode } from '@/lib/shikiHighlighter';
import { useTheme } from '@/hooks';
import type JSZipType from 'jszip';

interface ZipPreviewProps {
    src: string;
    filePath: string;
}

interface ZipEntry {
    name: string;
    dir: boolean;
    size: number;
    compressedSize: number;
    date: Date;
}

interface TreeNode {
    name: string;
    fullPath: string;
    isDir: boolean;
    size: number;
    compressedSize: number;
    date: Date;
    children: Map<string, TreeNode>;
}

// Max file size for preview (5MB)
const MAX_PREVIEW_SIZE = 5 * 1024 * 1024;

function buildTree(entries: ZipEntry[]): TreeNode {
    const root: TreeNode = {
        name: '',
        fullPath: '',
        isDir: true,
        size: 0,
        compressedSize: 0,
        date: new Date(),
        children: new Map(),
    };

    for (const entry of entries) {
        const parts = entry.name.split('/').filter(Boolean);
        let current = root;

        for (let i = 0; i < parts.length; i++) {
            const part = parts[i];
            const isLast = i === parts.length - 1;

            if (!current.children.has(part)) {
                current.children.set(part, {
                    name: part,
                    fullPath: parts.slice(0, i + 1).join('/'),
                    isDir: isLast ? entry.dir : true,
                    size: isLast ? entry.size : 0,
                    compressedSize: isLast ? entry.compressedSize : 0,
                    date: isLast ? entry.date : new Date(),
                    children: new Map(),
                });
            }

            current = current.children.get(part)!;
        }
    }

    return root;
}

function formatSize(bytes: number): string {
    if (bytes === 0) return '—';
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
    return `${(bytes / (1024 * 1024 * 1024)).toFixed(1)} GB`;
}

// Language detection for syntax highlighting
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

const IMAGE_EXTENSIONS = new Set(['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg', 'ico', 'bmp', 'avif']);

function isImageFile(name: string): boolean {
    const ext = name.split('.').pop()?.toLowerCase() || '';
    return IMAGE_EXTENSIONS.has(ext);
}

function getImageMimeType(name: string): string {
    const ext = name.split('.').pop()?.toLowerCase() || '';
    const mimeMap: Record<string, string> = {
        png: 'image/png',
        jpg: 'image/jpeg',
        jpeg: 'image/jpeg',
        gif: 'image/gif',
        webp: 'image/webp',
        svg: 'image/svg+xml',
        ico: 'image/x-icon',
        bmp: 'image/bmp',
        avif: 'image/avif',
    };
    return mimeMap[ext] || 'application/octet-stream';
}

interface TreeItemProps {
    node: TreeNode;
    depth: number;
    selectedPath: string | null;
    onFileClick: (path: string) => void;
}

function TreeItem({ node, depth, selectedPath, onFileClick }: TreeItemProps) {
    const [expanded, setExpanded] = useState(depth < 1);

    const sortedChildren = useMemo(() => {
        const children = Array.from(node.children.values());
        return children.sort((a, b) => {
            if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
            return a.name.localeCompare(b.name);
        });
    }, [node.children]);

    if (!node.isDir) {
        const isSelected = selectedPath === node.fullPath;
        return (
            <button
                type="button"
                onClick={() => onFileClick(node.fullPath)}
                className={cn(
                    'flex items-center gap-1.5 py-0.5 px-2 rounded text-sm font-mono w-full text-left',
                    isSelected ? 'bg-primary/15 text-primary' : 'hover:bg-muted/50'
                )}
                style={{ paddingLeft: `${depth * 20 + 8}px` }}
            >
                <File className="size-3.5 shrink-0 text-muted-foreground" />
                <span className="flex-1 truncate text-left">{node.name}</span>
                <span className="text-xs text-muted-foreground shrink-0">{formatSize(node.size)}</span>
            </button>
        );
    }

    return (
        <div>
            <button
                type="button"
                onClick={() => setExpanded(!expanded)}
                className="flex items-center gap-1.5 py-0.5 px-2 hover:bg-muted/50 rounded text-sm font-mono w-full text-left"
                style={{ paddingLeft: `${depth * 20 + 8}px` }}
            >
                {expanded ? (
                    <ChevronDown className="size-3.5 shrink-0 text-muted-foreground" />
                ) : (
                    <ChevronRight className="size-3.5 shrink-0 text-muted-foreground" />
                )}
                <Folder className="size-3.5 shrink-0 text-blue-500" />
                <span className="flex-1 truncate text-left">{node.name}</span>
                <span className="text-xs text-muted-foreground shrink-0">{i18n.t('artifactsUi.itemsCount', { n: node.children.size })}</span>
            </button>
            {expanded &&
                sortedChildren.map(child => (
                    <TreeItem key={child.fullPath} node={child} depth={depth + 1} selectedPath={selectedPath} onFileClick={onFileClick} />
                ))}
        </div>
    );
}

// Inner file content preview
function FileContentPreview({ filePath, zip }: { filePath: string; zip: JSZipType }) {
    const [content, setContent] = useState<string | null>(null);
    const [imageUrl, setImageUrl] = useState<string | null>(null);
    const [highlightedHtml, setHighlightedHtml] = useState<string | null>(null);
    const [isLoading, setIsLoading] = useState(true);
    const [error, setError] = useState<string | null>(null);
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';
    const objectUrlRef = useRef<string | null>(null);

    useEffect(() => {
        let mounted = true;

        // Clean up previous object URL
        if (objectUrlRef.current) {
            URL.revokeObjectURL(objectUrlRef.current);
            objectUrlRef.current = null;
        }

        const loadContent = async () => {
            try {
                setIsLoading(true);
                setError(null);
                setContent(null);
                setImageUrl(null);
                setHighlightedHtml(null);

                const file = zip.file(filePath);
                if (!file) {
                    throw new Error('File not found in archive');
                }

                const fileInfo = getFileTypeInfo(filePath);

                if (isImageFile(filePath)) {
                    const blob = await file.async('blob');
                    const mimeType = getImageMimeType(filePath);
                    const typedBlob = new Blob([blob], { type: mimeType });
                    const url = URL.createObjectURL(typedBlob);
                    objectUrlRef.current = url;
                    if (mounted) {
                        setImageUrl(url);
                        setIsLoading(false);
                    }
                    return;
                }

                if (fileInfo.type === 'text') {
                    // Check size before extracting
                    const internal = file as unknown as { _data?: { uncompressedSize?: number } };
                    const size = internal._data?.uncompressedSize ?? 0;
                    if (size > MAX_PREVIEW_SIZE) {
                        if (mounted) {
                            setError(i18n.t('artifactsUi.fileTooLargePreview', { size: formatSize(size) }));
                            setIsLoading(false);
                        }
                        return;
                    }

                    const text = await file.async('string');
                    if (mounted) {
                        setContent(text);
                        // Run syntax highlighting
                        const lang = getLanguageFromPath(filePath);
                        try {
                            const html = await highlightCode(text, lang, isDark);
                            if (mounted) {
                                setHighlightedHtml(html);
                            }
                        } catch {
                            // Fallback to plain text
                        }
                        setIsLoading(false);
                    }
                } else {
                    // Binary file - show info only
                    if (mounted) {
                        setError(i18n.t('artifactsUi.binaryFileInArchive', { type: fileInfo.extension.toUpperCase() }));
                        setIsLoading(false);
                    }
                }
            } catch (err) {
                if (mounted) {
                    setError(err instanceof Error ? err.message : 'Failed to extract file');
                    setIsLoading(false);
                }
            }
        };

        loadContent();

        return () => {
            mounted = false;
        };
    }, [filePath, zip, isDark]);

    // Clean up object URL on unmount
    useEffect(() => {
        return () => {
            if (objectUrlRef.current) {
                URL.revokeObjectURL(objectUrlRef.current);
            }
        };
    }, []);

    if (isLoading) {
        return (
            <div className="flex items-center justify-center h-full">
                <Loader2 className="size-6 animate-spin text-muted-foreground" />
            </div>
        );
    }

    if (error) {
        return (
            <div className="flex flex-col items-center justify-center h-full text-muted-foreground gap-2">
                <FileQuestion className="size-10 opacity-50" />
                <p className="text-sm">{error}</p>
            </div>
        );
    }

    if (imageUrl) {
        return (
            <div className="flex items-center justify-center h-full p-4">
                <img src={imageUrl} alt={filePath} className="max-w-full max-h-full object-contain" />
            </div>
        );
    }

    if (content !== null) {
        const bgColor = isDark ? 'color-mix(in srgb, var(--muted) 30%, var(--background))' : 'color-mix(in srgb, var(--muted) 80%, var(--background))';
        const lines = content.split('\n');

        return (
            <OverflowContainer className="h-full">
                <div className="font-mono text-[0.8125rem] leading-[1.5] whitespace-pre" style={{ backgroundColor: bgColor }}>
                    {highlightedHtml ? (
                        <div className="p-2" dangerouslySetInnerHTML={{ __html: highlightedHtml }} />
                    ) : (
                        <div className="p-2">
                            {lines.map((line, i) => (
                                <div key={i} className="flex">
                                    <span className="sticky left-0 z-10 shrink-0 min-w-[3rem] pr-4 pl-2 text-right text-muted-foreground/40 select-none">
                                        {i + 1}
                                    </span>
                                    <span className="flex-1 pl-2 pr-4">{line}</span>
                                </div>
                            ))}
                        </div>
                    )}
                </div>
            </OverflowContainer>
        );
    }

    return null;
}

export const ZipPreview = memo(function ZipPreview({ src }: ZipPreviewProps) {
    const [entries, setEntries] = useState<ZipEntry[]>([]);
    const [zip, setZip] = useState<JSZipType | null>(null);
    const [isLoading, setIsLoading] = useState(true);
    const [error, setError] = useState<string | null>(null);
    const [selectedFile, setSelectedFile] = useState<string | null>(null);

    useEffect(() => {
        let mounted = true;

        const loadZip = async () => {
            try {
                setIsLoading(true);
                setError(null);

                const response = await fetch(src);
                if (!response.ok) throw new Error('Failed to fetch archive');

                const arrayBuffer = await response.arrayBuffer();
                const JSZip = (await import('jszip')).default;
                const zipInstance = await JSZip.loadAsync(arrayBuffer);

                const zipEntries: ZipEntry[] = [];
                zipInstance.forEach((relativePath, file) => {
                    const internal = file as unknown as { _data?: { uncompressedSize?: number; compressedSize?: number } };
                    zipEntries.push({
                        name: relativePath,
                        dir: file.dir,
                        size: internal._data?.uncompressedSize ?? 0,
                        compressedSize: internal._data?.compressedSize ?? 0,
                        date: file.date,
                    });
                });

                if (mounted) {
                    setZip(zipInstance);
                    setEntries(zipEntries);
                    setIsLoading(false);
                }
            } catch (err) {
                if (mounted) {
                    setError(err instanceof Error ? err.message : 'Failed to load archive');
                    setIsLoading(false);
                }
            }
        };

        loadZip();

        return () => {
            mounted = false;
        };
    }, [src]);

    const tree = useMemo(() => buildTree(entries), [entries]);

    const totalSize = useMemo(() => entries.reduce((sum, e) => sum + e.size, 0), [entries]);
    const fileCount = useMemo(() => entries.filter(e => !e.dir).length, [entries]);
    const dirCount = useMemo(() => entries.filter(e => e.dir).length, [entries]);

    const sortedDisplayChildren = useMemo(() => {
        const children = Array.from(tree.children.values());
        return children.sort((a, b) => {
            if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
            return a.name.localeCompare(b.name);
        });
    }, [tree]);

    const handleFileClick = useCallback((path: string) => {
        setSelectedFile(path);
    }, []);

    const handleBack = useCallback(() => {
        setSelectedFile(null);
    }, []);

    if (isLoading) {
        return (
            <div className="flex items-center justify-center h-full">
                <Loader2 className="size-8 animate-spin text-muted-foreground" />
            </div>
        );
    }

    if (error) {
        return (
            <div className="flex items-center justify-center h-full text-destructive">
                <p>
                    {i18n.t('artifactsUi.failedLoadArchive')}: {error}
                </p>
            </div>
        );
    }

    // File preview mode
    if (selectedFile && zip) {
        return (
            <div className="flex flex-col h-full">
                {/* Header with back button and file path */}
                <div className="flex items-center gap-2 px-3 py-1.5 border-b border-border/50 text-xs">
                    <button
                        type="button"
                        onClick={handleBack}
                        className="flex items-center gap-1 text-muted-foreground hover:text-foreground transition-colors"
                    >
                        <ArrowLeft className="size-3.5" />
                        <span>{i18n.t('common.back')}</span>
                    </button>
                    <span className="text-muted-foreground/50">/</span>
                    <span className="font-mono text-muted-foreground truncate">{selectedFile}</span>
                </div>
                {/* Content preview */}
                <div className="flex-1 min-h-0">
                    <FileContentPreview filePath={selectedFile} zip={zip} />
                </div>
            </div>
        );
    }

    return (
        <div className="flex flex-col h-full">
            {/* Summary header */}
            <div className="flex items-center gap-3 px-4 py-2 border-b border-border/50 text-xs text-muted-foreground">
                <div className="flex items-center gap-1.5">
                    <FileArchive className="size-3.5" />
                    <span>{i18n.t('artifactsUi.filesCount', { n: fileCount })}</span>
                </div>
                {dirCount > 0 && (
                    <div className="flex items-center gap-1.5">
                        <Folder className="size-3.5" />
                        <span>{i18n.t('artifactsUi.foldersCount', { n: dirCount })}</span>
                    </div>
                )}
                <span>{i18n.t('artifactsUi.totalSize', { size: formatSize(totalSize) })}</span>
            </div>

            {/* Tree view */}
            <OverflowContainer className="flex-1 min-h-0">
                <div className={cn('py-2')}>
                    {sortedDisplayChildren.map(child => (
                        <TreeItem key={child.fullPath} node={child} depth={0} selectedPath={selectedFile} onFileClick={handleFileClick} />
                    ))}
                </div>
            </OverflowContainer>
        </div>
    );
});
