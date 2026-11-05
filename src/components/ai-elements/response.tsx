'use client';

import { cn } from '@/lib/utils';
import { type ComponentProps, memo, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Streamdown, defaultRemarkPlugins, defaultRehypePlugins } from 'streamdown';
import { chatSynthManager } from '@/hooks/useChatSynth';
import { useSettings } from '@/hooks/useSettings';
import { ImageContextMenuProvider, useImageContextMenuHandler } from '@/hooks/useImageContextMenu';
import remarkMath from 'remark-math';
import { AsyncCode } from './async-code-block';
import { StreamingContext } from './streaming-context';
import { visit } from 'unist-util-visit';
import type { Root, Element } from 'hast';
import { StreamingErrorBoundary } from '@/components/ErrorBoundary';
import { isPhoneShell } from '@/lib/phoneShell';
import { useDelayedAnimated } from '@/hooks/useDelayedAnimated';
import { useSmoothStreamContent } from '@/hooks/useSmoothStreamContent';
import { fadeComponents } from './fadeText';
import { recallImageDimensions, rememberImageDimensions, reservedImageBox } from '@/lib/imageDimensions';
import { AlmaLink } from '@/components/AlmaLink';
import { isAlmaUri } from '@/lib/almaUri';
import { parsePreviewUrl } from '@/lib/previewLink';
import { PreviewLinkChip } from './preview-link';
import { WebLink } from './web-link';
import { openFileReferenceLive } from '@/lib/fileReference';
import { toast } from 'sonner';
import { ArtifactWorkspaceContext } from '@/contexts/artifactWorkspaceContextDef';
import { useOpenHttpLink } from '@/hooks/useOpenHttpLink';
import { Wand2 } from 'lucide-react';
import { useI18n } from '@/hooks/useI18n';
import { withGfmOptions } from '@/lib/markdownGfm';
import { remarkTerminalBreaks } from '@/lib/markdownBreaks';

type ResponseProps = ComponentProps<typeof Streamdown> & {
    isStreaming?: boolean;
    /** Every newline is a line break: text a terminal agent wrote for a terminal. */
    hardBreaks?: boolean;
};

// Special host to mark local file URLs that should bypass rehype-harden
// Using https:// protocol with a special host so rehype-harden allows it
const LOCAL_FILE_HOST = 'alma-local-file.invalid';

// A src with a real URL scheme (http:, https:, data:, blob:, …). Checked AFTER
// the Windows-drive test so `C:/img.png` isn't mistaken for a `c:` scheme.
const URL_SCHEME_RE = /^[a-zA-Z][a-zA-Z0-9+.-]*:/;

/**
 * Local image references rehype-harden would block but we can serve through
 * the read-file-as-data-url IPC: file:// URLs, bare absolute paths (POSIX or
 * Windows drive), and scheme-less relative paths, which agents commonly emit
 * for images they saved into the thread workspace (e.g. `![cat](cat.png)`).
 * LocalImage resolves the relative ones against the workspace root.
 */
function isLocalImageRef(src: string): boolean {
    if (src.startsWith('file://')) return true;
    if (src.startsWith('//')) return false; // protocol-relative remote URL
    if (src.startsWith('/')) return true; // POSIX absolute path
    if (/^[a-zA-Z]:[\\/]/.test(src)) return true; // Windows drive path
    if (src.startsWith('#') || URL_SCHEME_RE.test(src)) return false;
    return true; // relative path → resolve against thread workspace
}

// Rehype plugin to convert local file references to a special https format before rehype-harden blocks them.
// Links get the same treatment: `[打开记录](2026-09-22.md)`, an absolute path or a
// file:// URL is a file the agent is pointing at, and harden would otherwise turn
// it into grey text ending in " [blocked]". ExternalLink opens it like a file pill.
function rehypeLocalFileImages() {
    return (tree: Root) => {
        visit(tree, 'element', (node: Element) => {
            if (node.tagName === 'a' && typeof node.properties?.href === 'string') {
                const href = node.properties.href;
                if (href && isLocalImageRef(href)) {
                    node.properties.href = `https://${LOCAL_FILE_HOST}/?link=${encodeURIComponent(href)}`;
                }
                return;
            }
            if (node.tagName === 'img' && node.properties?.src) {
                const src = String(node.properties.src);
                // Wrap local references in our special https format
                // file:///W:/path/image.jpg -> https://alma-local-file.invalid/?url=file:///W:/path/image.jpg
                if (isLocalImageRef(src)) {
                    node.properties.src = `https://${LOCAL_FILE_HOST}/?url=${encodeURIComponent(src)}`;
                }
            }
        });
    };
}

// Cache for file:// URL to data URL conversions to avoid repeated IPC calls
const fileUrlCache = new Map<string, string>();

// Helper function to extract the original file:// URL from our special format
function extractLocalFileUrl(src: string): string | null {
    try {
        const url = new URL(src);
        if (url.host === LOCAL_FILE_HOST) {
            const fileUrl = url.searchParams.get('url');
            return fileUrl ? decodeURIComponent(fileUrl) : null;
        }
    } catch {
        // Not a valid URL
    }
    return null;
}

// The original target of a local file link (see rehypeLocalFileImages), as a
// path openFileReferenceLive understands: file:// unwrapped and percent-decoded,
// an editor-style #L12 anchor dropped.
function extractLocalLinkPath(href: string | undefined): string | null {
    if (!href) return null;
    try {
        const url = new URL(href);
        if (url.host !== LOCAL_FILE_HOST) return null;
        let target = url.searchParams.get('link');
        if (!target) return null;
        target = target.replace(/#.*$/, '');
        if (target.startsWith('file://')) {
            target = target.slice('file://'.length);
            // file:///C:/x → C:/x
            if (/^\/[A-Za-z]:\//.test(target)) target = target.slice(1);
        }
        try {
            target = decodeURI(target);
        } catch {
            // Not percent-encoded after all: keep the text as written.
        }
        return target || null;
    } catch {
        return null;
    }
}

// Custom image component that handles local file URLs by converting them to data URLs
const LocalImage = ({ src, alt, className, ...props }: React.ImgHTMLAttributes<HTMLImageElement>) => {
    const [imageSrc, setImageSrc] = useState<string | undefined>(src);
    const [isLoading, setIsLoading] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [originalFileUrl, setOriginalFileUrl] = useState<string | null>(null);
    // Remote images qualify for annotate/zoom only once they measure as real
    // pictures rather than badges or inline icons.
    const [isLargePicture, setIsLargePicture] = useState(false);
    const contextMenu = useImageContextMenuHandler();
    // Workspace context: workspacePath resolves relative image paths agents
    // emit for files they saved into the thread workspace; threadId routes
    // annotate-to-edit requests back to this thread. Both null outside the
    // chat layout (export, prompt-app).
    const workspaceCtx = useContext(ArtifactWorkspaceContext);
    const workspacePath = workspaceCtx?.workspacePath ?? null;
    const threadId = workspaceCtx?.threadId ?? null;
    const { t } = useI18n();

    useEffect(() => {
        if (!src) return;

        // On thread switch this effect runs once with the PREVIOUS thread's
        // workspacePath (context updates async) and again with the right one.
        // Reset stale state up front and cancel the outgoing run: the first
        // run's failure — or its late-arriving IPC rejection — must not
        // survive into the rerun, whose cache-hit path doesn't touch
        // error/loading.
        let cancelled = false;
        setError(null);

        // Unwrap our special local file format; also accept a direct file://
        // URL (shouldn't happen with the rehype plugin, but handle anyway).
        const localRef = extractLocalFileUrl(src) ?? (src.startsWith('file://') ? src : null);

        if (!localRef) {
            // Remote URL — use as-is
            setOriginalFileUrl(null);
            setImageSrc(src);
            return;
        }

        // Resolve the reference to something the IPC can read: file:// URLs and
        // absolute paths pass through; relative paths resolve against the
        // thread workspace root.
        let fileUrl = localRef;
        const isAbsolute = localRef.startsWith('file://') || localRef.startsWith('/') || /^[a-zA-Z]:[\\/]/.test(localRef);
        if (!isAbsolute) {
            if (!workspacePath) {
                setError(`Cannot resolve relative image path: ${localRef}`);
                setImageSrc(undefined);
                return;
            }
            fileUrl = `${workspacePath.replace(/[\\/]+$/, '')}/${localRef.replace(/^\.\//, '')}`;
        }

        setOriginalFileUrl(fileUrl);

        // Check cache first
        const cached = fileUrlCache.get(fileUrl);
        if (cached) {
            setImageSrc(cached);
            setIsLoading(false);
            return;
        }

        setIsLoading(true);

        window.systemFile
            ?.readAsDataUrl(fileUrl)
            .then(result => {
                if (cancelled) return;
                if (result.success && result.dataUrl) {
                    fileUrlCache.set(fileUrl, result.dataUrl);
                    setImageSrc(result.dataUrl);
                } else {
                    setError(result.error || 'Failed to load image');
                    setImageSrc(undefined);
                }
            })
            .catch(err => {
                if (cancelled) return;
                console.error('Failed to load local image:', err);
                setError(err.message || 'Failed to load image');
                setImageSrc(undefined);
            })
            .finally(() => {
                if (!cancelled) setIsLoading(false);
            });

        return () => {
            cancelled = true;
        };
    }, [src, workspacePath]);

    // Measure remote images to decide if they're real pictures (annotatable) or
    // badges/icons. A probe Image() rather than the rendered <img>'s onLoad
    // avoids the cached-image race: when the same URL is already in cache, the
    // rendered <img> mounts with complete===true and never fires onLoad.
    useEffect(() => {
        if (!imageSrc || originalFileUrl) return; // local files are always annotatable
        let cancelled = false;
        const probe = new Image();
        const measure = () => {
            if (!cancelled) setIsLargePicture(probe.naturalWidth >= 100 && probe.naturalHeight >= 100);
        };
        probe.onload = measure;
        probe.src = imageSrc;
        if (probe.complete && probe.naturalWidth) measure();
        return () => {
            cancelled = true;
        };
    }, [imageSrc, originalFileUrl]);

    const handleContextMenu = useCallback(
        (event: React.MouseEvent<HTMLImageElement>) => {
            if (contextMenu && imageSrc) {
                // Extract filename from originalFileUrl or src
                const filename = originalFileUrl ? originalFileUrl.split('/').pop() : src?.split('/').pop();
                contextMenu.handleImageContextMenu(event, imageSrc, filename);
            }
        },
        [contextMenu, imageSrc, originalFileUrl, src]
    );

    // Annotate & Edit: same lightbox flow as attachment images
    // (MemoizedImageFilePart). threadId routes the annotated edit request back
    // to this thread.
    const openInLightbox = useCallback(
        async (annotate: boolean) => {
            if (!imageSrc || !window.lightboxWindow?.open) return;
            const filename = originalFileUrl ? originalFileUrl.split('/').pop() : src?.split('/').pop();
            // The annotator loads with crossOrigin='anonymous' and exports via
            // canvas.toDataURL(), so remote images without CORS headers would
            // fail there. Inline the bitmap as a data URL up front; fall back
            // to the raw URL if the fetch is CORS-blocked (CORS-enabled hosts
            // still work through the annotator's own loading).
            let lightboxUrl = imageSrc;
            let mediaType = (imageSrc.match(/^data:([^;,]+)/) || [])[1] || 'image/png';
            if (/^https?:/.test(imageSrc)) {
                try {
                    const blob = await (await fetch(imageSrc)).blob();
                    mediaType = blob.type || mediaType;
                    lightboxUrl = await new Promise<string>((resolve, reject) => {
                        const reader = new FileReader();
                        reader.onload = () => resolve(reader.result as string);
                        reader.onerror = () => reject(reader.error);
                        reader.readAsDataURL(blob);
                    });
                } catch {
                    // CORS-blocked — pass the original URL through
                }
            }
            try {
                await window.lightboxWindow.open({
                    images: [
                        {
                            id: imageSrc,
                            mediaType,
                            filename,
                            threadId: threadId ?? undefined,
                            url: lightboxUrl,
                        },
                    ],
                    currentIndex: 0,
                    annotate,
                });
            } catch (err) {
                console.error('Failed to open image in lightbox:', err);
            }
        },
        [imageSrc, originalFileUrl, src, threadId]
    );

    const handleAnnotate = useCallback(
        (event: React.MouseEvent<HTMLButtonElement>) => {
            event.preventDefault();
            event.stopPropagation();
            void openInLightbox(true);
        },
        [openInLightbox]
    );

    if (isLoading) {
        // A remount (virtual list scrolling the row back in) reserves the exact
        // final box from the size we learned on the first load, so nothing shifts.
        const known = recallImageDimensions(src ?? '');
        return (
            <span className={cn('inline-block rounded-md bg-muted', className)} style={known ? reservedImageBox(known, '60vh') : { width: 200, height: 150 }}>
                <span className="sr-only">Loading image...</span>
            </span>
        );
    }

    if (error) {
        return (
            <span className={cn('inline-flex items-center gap-1 rounded-md bg-destructive/10 px-2 py-1 text-sm text-destructive', className)}>
                <span>Failed to load: {originalFileUrl || src}</span>
            </span>
        );
    }

    if (!imageSrc) {
        return null;
    }

    // Locally resolved files (generated or workspace images) are always
    // annotatable and size-capped. Remote markdown images keep their natural
    // sizing and are annotatable too once they measure as real pictures —
    // tiny ones (badges, shields, inline icons) stay bare so the hover button
    // can't smother them.
    const isLocal = !!originalFileUrl;
    const annotatable = isLocal || isLargePicture;

    const imgEl = (
        <img
            src={imageSrc}
            alt={alt}
            className={cn(
                'max-w-full h-auto rounded-md',
                // 60vh instead of a fixed 24rem: tall (portrait) images were
                // shrinking to ~300px wide in a roomy chat column.
                isLocal && 'max-h-[60vh] w-auto',
                annotatable && 'cursor-pointer hover:opacity-90 transition-opacity',
                className
            )}
            onClick={annotatable ? () => void openInLightbox(false) : undefined}
            onContextMenu={handleContextMenu}
            onLoad={e => {
                if (src) rememberImageDimensions(src, { width: e.currentTarget.naturalWidth, height: e.currentTarget.naturalHeight });
            }}
            {...props}
        />
    );

    // Wrapper is a <span>: markdown imgs live inside <p>, where a <div> would
    // be invalid nesting.
    if (!annotatable) {
        return imgEl;
    }

    return (
        <span className="group/img relative inline-block">
            {imgEl}
            <button
                type="button"
                onClick={handleAnnotate}
                title={t('chat.imageAnnotate.imageButtonTitle')}
                className="absolute top-2 right-2 flex items-center gap-1 rounded-md bg-black/60 px-2 py-1 text-xs text-white opacity-0 backdrop-blur-sm transition-opacity group-hover/img:opacity-100 hover:bg-black/80"
            >
                <Wand2 className="size-3.5" />
                {t('chat.imageAnnotate.button')}
            </button>
        </span>
    );
};

const LocalFileLink = ({ path, className, children }: { path: string; className?: string; children?: React.ReactNode }) => {
    const { t } = useI18n();
    const open = useCallback(
        (e: React.MouseEvent<HTMLAnchorElement>) => {
            e.preventDefault();
            void openFileReferenceLive(path).then(outcome => {
                if (outcome === 'opened') return;
                // No workspace to preview in (export, prompt-app): an absolute path
                // can still be shown in Finder / Explorer.
                if (outcome === 'no-workspace' && /^([/]|[A-Za-z]:[\\/])/.test(path) && window.systemFile?.showItemInFolder) {
                    void window.systemFile.showItemInFolder(path);
                    return;
                }
                toast.error(t('chat.fileReference.notFound', { name: path }));
            });
        },
        [path, t]
    );
    return (
        <a
            href="#"
            title={path}
            onClick={open}
            className={cn(
                'wrap-anywhere font-medium text-primary/90 underline decoration-primary/30 decoration-1 underline-offset-[3px] transition-colors hover:text-primary hover:decoration-primary/70',
                className
            )}
            data-streamdown="link"
        >
            {children}
        </a>
    );
};

// Custom link component. Evidence links open in Alma's built-in browser so
// verification stays inside the app (Cmd/Ctrl+click or the chat.openLinksInApp
// setting for the system browser). Preserves streamdown's default link styles.
const ExternalLink = ({ href, className, children, ...props }: React.AnchorHTMLAttributes<HTMLAnchorElement>) => {
    const workspaceCtx = useContext(ArtifactWorkspaceContext);
    const openHttpLink = useOpenHttpLink();
    const handleClick = useCallback(
        (e: React.MouseEvent<HTMLAnchorElement>) => {
            if (href && (href.startsWith('http://') || href.startsWith('https://'))) {
                e.preventDefault();
                openHttpLink(href, e);
            }
        },
        [href, openHttpLink]
    );

    // A link to a file on disk → open it in the Files preview, like a file pill.
    const localPath = extractLocalLinkPath(href);
    if (localPath) {
        return (
            <LocalFileLink path={localPath} className={className}>
                {children}
            </LocalFileLink>
        );
    }

    // A bare localhost preview URL → the one-click Preview chip instead of an
    // external-browser link (only inside a workspace chat, where there's one to open).
    const preview = workspaceCtx && href ? parsePreviewUrl(href) : null;
    if (preview) {
        return <PreviewLinkChip url={preview.url} label={preview.label} className={className} />;
    }

    // Internal alma:// deep links render as inline cards that route inside
    // the app instead of opening a new tab.
    if (isAlmaUri(href)) {
        return (
            <AlmaLink href={href!} className={className}>
                {children}
            </AlmaLink>
        );
    }

    // Real web links: favicon + short description, Codex-style.
    if (href && (href.startsWith('http://') || href.startsWith('https://'))) {
        return (
            <WebLink href={href} className={className} {...props}>
                {children}
            </WebLink>
        );
    }

    const isIncomplete = href === 'streamdown:incomplete-link';

    return (
        <a
            href={href}
            className={cn(
                'wrap-anywhere font-medium text-primary/90 underline decoration-primary/30 decoration-1 underline-offset-[3px] transition-colors hover:text-primary hover:decoration-primary/70',
                className
            )}
            data-incomplete={isIncomplete}
            data-streamdown="link"
            rel="noreferrer"
            target="_blank"
            onClick={handleClick}
            {...props}
        >
            {children}
        </a>
    );
};

export const Response = memo(
    ({ className, isStreaming = false, hardBreaks = false, components, ...props }: ResponseProps) => {
        const containerRef = useRef<HTMLDivElement>(null);
        const charCounterRef = useRef(0);
        const { settings } = useSettings();

        // Smoother: feeds chars at controlled rate to mask raw chunk arrivals
        // (LobeHub achieves smoothness purely via per-word CSS fade; we do BOTH
        // because Streamdown's useTransition can defer commits, leaving raw
        // chunks visible as pops when chunks contain many chars).
        // Defense-in-depth: the <alma_notification> overview channel is already
        // stripped server-side (both from streamed deltas and the persisted
        // message), so this normally matches nothing. It's a cheap safety net
        // against any leak — and a dangling unclosed tag mid-stream — so raw XML
        // never reaches the user.
        const rawContent = (typeof props.children === 'string' ? props.children : '')
            .replace(/<alma_notification>[\s\S]*?<\/alma_notification>/g, '')
            .replace(/<alma_notification>[\s\S]*$/, '');
        const { content: displayContent, isAnimating } = useSmoothStreamContent(rawContent, isStreaming);
        const animatedFlag = isStreaming || isAnimating;
        const showStreamingEffects = useDelayedAnimated(animatedFlag);
        const streamdownMode = animatedFlag || showStreamingEffects ? 'streaming' : 'static';

        // Initialize synth with settings
        useEffect(() => {
            const soundConfig = settings?.chat.soundEffects;
            if (soundConfig?.enabled && soundConfig.synthPreset !== 'off') {
                chatSynthManager.initialize();
                chatSynthManager.setVolume(soundConfig.volume);
                chatSynthManager.setPreset(soundConfig.synthPreset);
            }
        }, [settings?.chat.soundEffects]);

        // Track content changes for sound effects.
        // IMPORTANT: This effect must NOT depend on displayContent (which changes every frame
        // from the smoother). Instead it depends on props.children (raw delta arrivals, ~10-20/sec).
        const previousRawContentRef = useRef(rawContent);
        useEffect(() => {
            const currentContent = rawContent;
            const previousContent = previousRawContentRef.current;
            const contentChanged = currentContent !== previousContent;
            const contentIncreased = currentContent.length > previousContent.length;

            if (isStreaming && contentChanged && contentIncreased) {
                const soundConfig = settings?.chat.soundEffects;
                if (soundConfig?.enabled && soundConfig.synthPreset !== 'off') {
                    // Calculate number of new characters
                    const newCharsCount = currentContent.length - previousContent.length;

                    // Play a note every 2 characters (like ryos)
                    for (let i = 0; i < newCharsCount; i++) {
                        charCounterRef.current++;
                        if (charCounterRef.current % 2 === 0) {
                            chatSynthManager.playNote();
                        }
                    }
                }
            }

            // Reset counter when streaming stops
            if (!isStreaming && previousRawContentRef.current !== rawContent) {
                charCounterRef.current = 0;
            }

            previousRawContentRef.current = rawContent;
        }, [isStreaming, rawContent, settings?.chat.soundEffects]);

        // Reset counter on unmount
        useEffect(() => {
            return () => {
                charCounterRef.current = 0;
            };
        }, []);

        // Merge custom components with the ExternalLink component, AsyncCode, and LocalImage
        // AsyncCode uses async highlighting to prevent UI blocking with large code blocks
        // LocalImage handles file:// URLs by converting them to data URLs via IPC
        // Note: isStreaming is passed via StreamingContext to avoid recreating components
        const mergedComponents = useMemo(
            () => ({
                a: ExternalLink,
                code: AsyncCode,
                img: LocalImage,
                // Always include word-fade overrides so the components map
                // reference stays stable. CSS only animates spans inside
                // .streaming-response, so old/completed messages render the
                // spans inert (no animation, no perceptible cost).
                ...fadeComponents,
                ...components,
            }),
            [components]
        );

        // Track singleDollarTextMath with local state to ensure re-render when settings change
        const [singleDollarTextMath, setSingleDollarTextMath] = useState(settings?.chat.singleDollarTextMath ?? false);
        useEffect(() => {
            setSingleDollarTextMath(settings?.chat.singleDollarTextMath ?? false);
        }, [settings?.chat.singleDollarTextMath]);

        // Build remarkPlugins with singleDollarTextMath setting
        const remarkPlugins = useMemo(() => {
            // Replace the default math plugin with our configured version
            const plugins = Object.entries(defaultRemarkPlugins).map(([key, plugin]) => {
                if (key === 'math') {
                    return [remarkMath, { singleDollarTextMath }] as const;
                }
                return withGfmOptions(key, plugin);
            });
            return (hardBreaks ? [...plugins, remarkTerminalBreaks] : plugins) as Parameters<typeof Streamdown>[0]['remarkPlugins'];
        }, [singleDollarTextMath, hardBreaks]);

        // Build rehypePlugins ONCE — array reference must stay stable to avoid
        // Streamdown's Block memo re-rendering every block on each render.
        const rehypePlugins = useMemo(
            () => [rehypeLocalFileImages, ...Object.values(defaultRehypePlugins)] as Parameters<typeof Streamdown>[0]['rehypePlugins'],
            []
        );

        // Manually remove streaming-response class when display animation ends
        // This avoids the flicker caused by key change while ensuring cursor is removed
        useEffect(() => {
            if (!showStreamingEffects && containerRef.current) {
                const streamingEl = containerRef.current.querySelector('.streaming-response');
                if (streamingEl) {
                    streamingEl.classList.remove('streaming-response');
                }
            }
        }, [showStreamingEffects]);

        // Mark blocks that were already rendered at mount time so they skip the
        // streaming fade-in. Without this, switching away from a thread mid-
        // generation and back triggers a full remount: every existing markdown
        // block is a fresh DOM node and the streamingTextReveal animation
        // replays from start. Blocks added later (during ongoing streaming)
        // don't carry the marker and still fade in normally.
        useLayoutEffect(() => {
            const streamingEl = containerRef.current?.querySelector('.streaming-response');
            if (!streamingEl) return;
            for (const child of Array.from(streamingEl.children)) {
                (child as HTMLElement).dataset.preMounted = '';
            }
        }, []);

        return (
            <StreamingContext.Provider value={showStreamingEffects}>
                <ImageContextMenuProvider>
                    <div ref={containerRef} className="relative">
                        <StreamingErrorBoundary>
                            <Streamdown
                                key={`streamdown-${singleDollarTextMath}`}
                                className={cn(
                                    'alma-prose size-full [&>*:first-child]:mt-0 [&>*:last-child]:mb-0',
                                    showStreamingEffects && 'streaming-response',
                                    className
                                )}
                                components={mergedComponents}
                                remarkPlugins={remarkPlugins}
                                rehypePlugins={rehypePlugins}
                                // streaming mode: block-level memoization (only last block re-renders)
                                // static mode only for completed history so thread-open
                                // height restore sees real content on the first layout.
                                {...props}
                                // Phone: no table copy/download row (long-press
                                // copies the message; a CSV download has nowhere
                                // to go on iOS). Code blocks keep their header copy.
                                controls={isPhoneShell() ? { table: false, mermaid: false } : props.controls}
                                mode={streamdownMode}
                                children={displayContent}
                            />
                        </StreamingErrorBoundary>
                    </div>
                </ImageContextMenuProvider>
            </StreamingContext.Provider>
        );
    },
    (prevProps, nextProps) => prevProps.children === nextProps.children && prevProps.isStreaming === nextProps.isStreaming
);

Response.displayName = 'Response';
