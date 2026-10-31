import { useState, useEffect, useCallback, useRef } from 'react';
import {
    X,
    ChevronLeft,
    ChevronRight,
    ExternalLink,
    Download,
    Copy,
    Check,
    Pencil,
    Square,
    Circle,
    ArrowUpRight,
    MousePointer2,
    Undo2,
    Redo2,
    Trash2,
    Wand2,
    Loader2,
} from 'lucide-react';
import { Button } from '@/components/ui/button';
import { useI18n } from '@/hooks';
import { copyImageFromUrlToClipboard } from '@/lib/clipboard';
import { WindowControls } from '@/components/WindowControls';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { ImageAnnotator, type ImageAnnotatorHandle, type AnnotationTool, type RegionInfo } from '@/components/ImageAnnotator';
import { annotationDraft } from '@/lib/herdr/annotate';

// Annotation palette — high-contrast colors that read on most images.
const ANNO_COLORS = ['#ef4444', '#f59e0b', '#84cc16', '#06b6d4', '#d946ef', '#ffffff'];
const ANNO_TOOLS: { tool: AnnotationTool; Icon: typeof Pencil; labelKey: string }[] = [
    { tool: 'select', Icon: MousePointer2, labelKey: 'select' },
    { tool: 'rect', Icon: Square, labelKey: 'rect' },
    { tool: 'ellipse', Icon: Circle, labelKey: 'ellipse' },
    { tool: 'brush', Icon: Pencil, labelKey: 'brush' },
    { tool: 'arrow', Icon: ArrowUpRight, labelKey: 'arrow' },
];

interface PromptLabels {
    directive: string;
    sourcePathLabel: string;
    visibleHeader: string;
    overallLabel: string;
}

// Build the localized edit instruction. The user-facing part (header + a clean numbered list of
// region changes + optional note) renders as a tidy message; the machine scaffolding the AI needs
// — the firm "edit this file, don't regenerate" directive and the source's absolute path — is
// tucked into a <system-reminder>, which the chat collapses into a small "System note" instead of
// showing a wall of raw text/paths.
// Circled digits read as a number AND survive markdown verbatim — unlike "1. " which the chat
// renders as an ordered list whose marker the prose style hides (so the number vanished).
const circledNumber = (n: number): string => (n >= 1 && n <= 20 ? '①②③④⑤⑥⑦⑧⑨⑩⑪⑫⑬⑭⑮⑯⑰⑱⑲⑳'[n - 1] : `${n}.`);

function buildEditInstruction(regions: RegionInfo[], overallNote: string, sourcePath: string | undefined, L: PromptLabels): string {
    const lines = regions.filter(r => r.label.trim()).map(r => `${circledNumber(r.index)} ${r.label.trim()}`);
    const visible: string[] = [];
    // Two-space hard breaks keep each region on its own line without triggering list rendering.
    if (lines.length) visible.push(`**${L.visibleHeader}**\n\n${lines.join('  \n')}`);
    const note = overallNote.trim();
    if (note) visible.push(`${L.overallLabel}${note}`);

    // Machine-readable card data on the FIRST reminder line — the chat renders an elegant card from
    // this (colored badges per region); falls back to the plain visible markdown if absent/unparsed.
    const cardData = JSON.stringify({
        r: regions.filter(r => r.label.trim()).map(r => ({ i: r.index, c: r.color, l: r.label.trim() })),
        n: overallNote.trim() || undefined,
    });
    const reminder: string[] = [`alma-image-edit:${cardData}`, L.directive];
    if (sourcePath) reminder.push(`${L.sourcePathLabel}${sourcePath}`);

    return `${visible.join('\n\n')}\n\n<system-reminder>\n${reminder.join('\n')}\n</system-reminder>`;
}

interface MermaidPromptLabels {
    directive: string;
    sourceLabel: string;
    visibleHeader: string;
    overallLabel: string;
}

// Mermaid variant of the edit instruction: the annotated PNG is only a visual pointer — the real
// edit target is the diagram's mermaid SOURCE, carried verbatim in the reminder so the AI rewrites
// the code (and the chat re-renders the diagram) instead of repainting a bitmap.
function buildMermaidEditInstruction(regions: RegionInfo[], overallNote: string, mermaidSource: string, L: MermaidPromptLabels): string {
    const lines = regions.filter(r => r.label.trim()).map(r => `${circledNumber(r.index)} ${r.label.trim()}`);
    const visible: string[] = [];
    if (lines.length) visible.push(`**${L.visibleHeader}**\n\n${lines.join('  \n')}`);
    const note = overallNote.trim();
    if (note) visible.push(`${L.overallLabel}${note}`);

    const cardData = JSON.stringify({
        r: regions.filter(r => r.label.trim()).map(r => ({ i: r.index, c: r.color, l: r.label.trim() })),
        n: note || undefined,
    });
    const reminder: string[] = [`alma-mermaid-edit:${cardData}`, L.directive, `${L.sourceLabel}\n\`\`\`mermaid\n${mermaidSource}\n\`\`\``];

    return `${visible.join('\n\n')}\n\n<system-reminder>\n${reminder.join('\n')}\n</system-reminder>`;
}

interface GalleryImage {
    id: string;
    mediaType: string;
    filename?: string;
    threadId?: string;
    threadTitle?: string;
    messageId?: string;
    partIndex?: number;
    createdAt?: string;
    url?: string; // Direct URL - if provided, skip API fetch
    /** Mermaid source of a rasterized diagram — switches annotate-to-edit into "rewrite the mermaid code" mode. */
    mermaidSource?: string;
    /** The herdr agent chat the image came from: the marked image and its notes go back to that chat's composer. */
    herdrChat?: string;
}

interface LightboxParams {
    images: GalleryImage[];
    currentIndex: number;
    totalCount?: number;
    hasMore?: boolean;
    /** Open directly in annotate-to-edit mode (from the in-thread "标注编辑" button). */
    annotate?: boolean;
}

const PAGE_SIZE = 30;

// Fetch image URL by id
async function fetchImageUrl(baseURL: string, imageId: string): Promise<string | null> {
    try {
        const response = await fetch(`${baseURL}/api/gallery/images/${imageId}`);
        if (!response.ok) return null;
        const data = await response.json();
        return data.url ?? null;
    } catch {
        return null;
    }
}

export function LightboxWindow() {
    const { t } = useI18n();
    const [images, setImages] = useState<GalleryImage[]>([]);
    const [currentIndex, setCurrentIndex] = useState(0);
    const [totalCount, setTotalCount] = useState(0);
    const [hasMore, setHasMore] = useState(false);
    const [imageUrl, setImageUrl] = useState<string | null>(null);
    const [isLoading, setIsLoading] = useState(true);
    const [loadError, setLoadError] = useState<string | null>(null);
    const [isLoadingMore, setIsLoadingMore] = useState(false);
    const [copySuccess, setCopySuccess] = useState(false);
    const [baseURL, setBaseURL] = useState<string>('');
    const isLoadingMoreRef = useRef(false);
    const pendingAdvanceRef = useRef(false); // Track if user wants to advance after load more
    const prevImagesLengthRef = useRef(0); // Track previous images length to detect new images
    const { isMac } = usePlatformContext();

    // Current image metadata from array
    const imageMetadata = images[currentIndex] || null;

    // ── Annotate-to-edit state ────────────────────────────────────────────────
    const annotatorRef = useRef<ImageAnnotatorHandle>(null);
    const [annotateMode, setAnnotateMode] = useState(false);
    const [annoTool, setAnnoTool] = useState<AnnotationTool>('rect');
    const [annoColor, setAnnoColor] = useState(ANNO_COLORS[0]);
    const [overallNote, setOverallNote] = useState('');
    const [annoState, setAnnoState] = useState<{ canUndo: boolean; canRedo: boolean; regions: RegionInfo[] }>({ canUndo: false, canRedo: false, regions: [] });
    const [isApplying, setIsApplying] = useState(false);
    // The image must belong to a thread or a herdr chat for us to send the edit back into the conversation.
    const canAnnotate = !!(imageMetadata?.threadId || imageMetadata?.herdrChat) && !!imageUrl && !loadError;
    const labeledCount = annoState.regions.filter(r => r.label.trim()).length;

    const exitAnnotate = useCallback(() => {
        setAnnotateMode(false);
        setOverallNote('');
        setAnnoState({ canUndo: false, canRedo: false, regions: [] });
    }, []);

    // Exit annotate mode when the user navigates to a different image — but skip the first run
    // so an `annotate: true` open (from the in-thread button) stays in annotate mode.
    const annotateNavInitRef = useRef(false);
    useEffect(() => {
        if (!annotateNavInitRef.current) {
            annotateNavInitRef.current = true;
            return;
        }
        setAnnotateMode(false);
        setOverallNote('');
    }, [currentIndex]);

    const handleApplyEdit = useCallback(async () => {
        if (!annotatorRef.current || !(imageMetadata?.threadId || imageMetadata?.herdrChat) || isApplying) return;
        if (labeledCount === 0 && !overallNote.trim()) return; // nothing to apply
        setIsApplying(true);
        try {
            const dataUrl = annotatorRef.current.flatten();
            if (!dataUrl) throw new Error('Failed to flatten annotations');
            if (imageMetadata.herdrChat) {
                // An agent in a terminal: the marked image and the notes go into
                // its composer for the user to finish and send, as on iOS.
                await window.lightboxWindow?.annotateForHerdr?.({
                    chat: imageMetadata.herdrChat,
                    image: dataUrl,
                    draft: annotationDraft(t('herdr.annotate.header'), annoState.regions, overallNote),
                });
                window.lightboxWindow?.close?.();
                return;
            }
            if (!imageMetadata.threadId) return;
            const blob = await (await fetch(dataUrl)).blob();
            // Upload the annotated PNG to the local gallery cache, reusing the same endpoint the
            // composer uses. The response's filePath is the on-disk location, which we embed in
            // the instruction so the Agent edits THAT exact file (`alma image edit <filePath>`)
            // instead of guessing a path and falling back to generating a brand-new image.
            const resp = await fetch(`${baseURL}/api/attachments/image`, {
                method: 'POST',
                headers: { 'Content-Type': blob.type || 'image/png' },
                body: blob,
            });
            if (!resp.ok) throw new Error(`upload failed: HTTP ${resp.status}`);
            const { url, mediaType, filePath } = (await resp.json()) as { url: string; mediaType?: string; filePath?: string };
            const instruction = imageMetadata.mermaidSource
                ? buildMermaidEditInstruction(annoState.regions, overallNote, imageMetadata.mermaidSource, {
                      directive: t('chat.mermaidAnnotate.prompt.directive'),
                      sourceLabel: t('chat.mermaidAnnotate.prompt.sourceLabel'),
                      visibleHeader: t('chat.mermaidAnnotate.prompt.visibleHeader'),
                      overallLabel: t('chat.imageAnnotate.prompt.overallLabel'),
                  })
                : buildEditInstruction(annoState.regions, overallNote, filePath, {
                      directive: t('chat.imageAnnotate.prompt.directive'),
                      sourcePathLabel: t('chat.imageAnnotate.prompt.sourcePathLabel'),
                      visibleHeader: t('chat.imageAnnotate.prompt.visibleHeader'),
                      overallLabel: t('chat.imageAnnotate.prompt.overallLabel'),
                  });
            await window.lightboxWindow?.editImageInThread?.({
                threadId: imageMetadata.threadId,
                imageUrl: url,
                mediaType: mediaType || 'image/png',
                instruction,
            });
            // The main window takes over from here; close the lightbox.
            window.lightboxWindow?.close?.();
        } catch (error) {
            console.error('Failed to apply annotated edit:', error);
            setIsApplying(false);
        }
    }, [annoState.regions, overallNote, labeledCount, imageMetadata, baseURL, isApplying, t]);

    // Zoom state - combined to reduce renders
    const [transform, setTransform] = useState({ scale: 1, x: 0, y: 0 });
    const [isDraggingState, setIsDraggingState] = useState(false);
    const imageContainerRef = useRef<HTMLDivElement>(null);
    const lastTouchDistance = useRef<number | null>(null);
    const lastTouchCenter = useRef<{ x: number; y: number } | null>(null);
    const isDragging = useRef(false);
    const lastDragPosition = useRef<{ x: number; y: number } | null>(null);
    const isPinching = useRef(false);

    // Derived values for compatibility
    const scale = transform.scale;
    const position = { x: transform.x, y: transform.y };

    // Reset zoom when image changes
    useEffect(() => {
        setTransform({ scale: 1, x: 0, y: 0 });
    }, [currentIndex]);

    // Initialize API base URL on mount
    useEffect(() => {
        const init = async () => {
            const info = await window.apiServer.getInfo();
            if (info.baseURL) {
                setBaseURL(info.baseURL);
            }
        };
        init();
    }, []);

    const applyLightboxParams = useCallback((params: LightboxParams) => {
        setImages(params.images);
        setCurrentIndex(Math.min(Math.max(params.currentIndex, 0), Math.max(params.images.length - 1, 0)));
        setImageUrl(null);
        setLoadError(null);
        setIsLoading(params.images.length > 0);
        setTotalCount(params.totalCount ?? params.images.length);
        setHasMore(params.hasMore ?? false);
        if (params.annotate) setAnnotateMode(true);
    }, []);

    // Listen for updates from main process. Fetch initial params after subscribing,
    // because the first one-shot IPC update can otherwise be sent before this effect runs.
    useEffect(() => {
        if (!window.lightboxWindow?.onUpdate) return;

        let cancelled = false;
        const unsubscribe = window.lightboxWindow.onUpdate(applyLightboxParams);

        window.lightboxWindow
            .getInitialParams()
            .then(params => {
                if (!cancelled && params) {
                    applyLightboxParams(params);
                }
            })
            .catch(error => {
                console.error('Failed to load initial lightbox params:', error);
            });

        return () => {
            cancelled = true;
            unsubscribe();
        };
    }, [applyLightboxParams]);

    // Update current image when index changes
    useEffect(() => {
        if (images.length === 0) {
            setImageUrl(null);
            setLoadError(null);
            setIsLoading(false);
            return;
        }

        const currentImage = images[currentIndex];
        if (!currentImage) {
            setImageUrl(null);
            setLoadError('Image not found');
            setIsLoading(false);
            return;
        }

        setImageUrl(null);
        setLoadError(null);

        // If image has direct URL, use it immediately
        if (currentImage.url) {
            setImageUrl(currentImage.url);
            setIsLoading(false);
            return;
        }

        // Need baseURL for API fetch
        if (!baseURL) {
            setIsLoading(true);
            return;
        }

        const currentImageId = currentImage.id;
        let cancelled = false;
        setIsLoading(true);

        fetchImageUrl(baseURL, currentImageId).then(url => {
            if (cancelled) return;

            if (url) {
                setImageUrl(url);
                setLoadError(null);
            } else {
                setImageUrl(null);
                setLoadError('Failed to load image');
            }
            setIsLoading(false);
        });

        return () => {
            cancelled = true;
        };
    }, [baseURL, images, currentIndex]);

    // Load more images from API
    const loadMoreImages = useCallback(async () => {
        if (!baseURL || !hasMore || isLoadingMoreRef.current) return;
        isLoadingMoreRef.current = true;
        setIsLoadingMore(true);

        try {
            const response = await fetch(`${baseURL}/api/gallery/images?limit=${PAGE_SIZE}&offset=${images.length}`);
            if (!response.ok) return;

            const data = await response.json();
            if (data.images && data.images.length > 0) {
                setImages(prev => [...prev, ...data.images]);
                setHasMore(data.hasMore ?? false);
                if (typeof data.total === 'number') {
                    setTotalCount(data.total);
                }
            } else {
                setHasMore(false);
            }
        } catch (err) {
            console.error('Failed to load more images:', err);
        } finally {
            setIsLoadingMore(false);
            isLoadingMoreRef.current = false;
        }
    }, [baseURL, hasMore, images.length]);

    // Load more when approaching the end of the list
    useEffect(() => {
        if (hasMore && currentIndex >= images.length - 5) {
            loadMoreImages();
        }
    }, [currentIndex, images.length, hasMore, loadMoreImages]);

    // Advance to next image when new images are loaded and user was waiting
    useEffect(() => {
        if (pendingAdvanceRef.current && images.length > prevImagesLengthRef.current) {
            // New images have been loaded, advance to the next one
            pendingAdvanceRef.current = false;
            setCurrentIndex(prevImagesLengthRef.current); // Go to first of the newly loaded images
        }
        prevImagesLengthRef.current = images.length;
    }, [images.length]);

    const handleClose = useCallback(() => {
        if (window.lightboxWindow?.close) {
            window.lightboxWindow.close();
        } else {
            window.close();
        }
    }, []);

    const handlePrev = useCallback(() => {
        setCurrentIndex(prev => (prev === 0 ? images.length - 1 : prev - 1));
    }, [images.length]);

    const handleNext = useCallback(() => {
        setCurrentIndex(prev => {
            // If at the last image
            if (prev === images.length - 1) {
                if (hasMore) {
                    // Mark that user wants to advance after load more completes
                    pendingAdvanceRef.current = true;
                    // Trigger load more - the useEffect will advance when new images arrive
                    loadMoreImages();
                    return prev; // Stay at current index while loading
                }
                return 0; // Wrap around if no more images
            }
            return prev + 1;
        });
    }, [images.length, hasMore, loadMoreImages]);

    // Zoom handlers
    const handleWheel = useCallback((e: React.WheelEvent) => {
        e.preventDefault();
        const delta = e.deltaY > 0 ? 0.9 : 1.1;
        setTransform(prev => ({
            ...prev,
            scale: Math.min(Math.max(prev.scale * delta, 0.5), 5),
        }));
    }, []);

    const handleTouchStart = useCallback((e: React.TouchEvent) => {
        if (e.touches.length === 2) {
            e.preventDefault();
            // Pinch start
            isPinching.current = true;
            const touch1 = e.touches[0];
            const touch2 = e.touches[1];
            const distance = Math.hypot(touch2.clientX - touch1.clientX, touch2.clientY - touch1.clientY);
            lastTouchDistance.current = distance;
            lastTouchCenter.current = {
                x: (touch1.clientX + touch2.clientX) / 2,
                y: (touch1.clientY + touch2.clientY) / 2,
            };
        } else if (e.touches.length === 1) {
            // Pan start
            isDragging.current = true;
            lastDragPosition.current = { x: e.touches[0].clientX, y: e.touches[0].clientY };
        }
    }, []);

    const handleTouchMove = useCallback((e: React.TouchEvent) => {
        if (e.touches.length === 2 && lastTouchDistance.current !== null && lastTouchCenter.current !== null) {
            e.preventDefault();
            // Pinch zoom with position adjustment to zoom around pinch center
            const touch1 = e.touches[0];
            const touch2 = e.touches[1];
            const distance = Math.hypot(touch2.clientX - touch1.clientX, touch2.clientY - touch1.clientY);
            const currentCenter = {
                x: (touch1.clientX + touch2.clientX) / 2,
                y: (touch1.clientY + touch2.clientY) / 2,
            };

            // Calculate scale change
            const scaleRatio = distance / lastTouchDistance.current;

            // Calculate pan from center movement
            const panDeltaX = currentCenter.x - lastTouchCenter.current.x;
            const panDeltaY = currentCenter.y - lastTouchCenter.current.y;

            // Get container center for coordinate transformation
            const container = imageContainerRef.current;
            if (container) {
                const rect = container.getBoundingClientRect();
                const containerCenterX = rect.left + rect.width / 2;
                const containerCenterY = rect.top + rect.height / 2;

                // Pinch center relative to container center
                const pinchX = currentCenter.x - containerCenterX;
                const pinchY = currentCenter.y - containerCenterY;

                // Update transform in a single state update for better performance
                setTransform(prev => {
                    const newScale = Math.min(Math.max(prev.scale * scaleRatio, 0.5), 5);
                    const actualRatio = newScale / prev.scale;

                    return {
                        scale: newScale,
                        x: pinchX * (1 - actualRatio) + prev.x * actualRatio + panDeltaX,
                        y: pinchY * (1 - actualRatio) + prev.y * actualRatio + panDeltaY,
                    };
                });
            }

            lastTouchDistance.current = distance;
            lastTouchCenter.current = currentCenter;
        } else if (e.touches.length === 1 && isDragging.current && lastDragPosition.current) {
            e.preventDefault();
            // Pan
            const deltaX = e.touches[0].clientX - lastDragPosition.current.x;
            const deltaY = e.touches[0].clientY - lastDragPosition.current.y;
            lastDragPosition.current = { x: e.touches[0].clientX, y: e.touches[0].clientY };
            setTransform(prev => ({ ...prev, x: prev.x + deltaX, y: prev.y + deltaY }));
        }
    }, []);

    const handleTouchEnd = useCallback(() => {
        lastTouchDistance.current = null;
        lastTouchCenter.current = null;
        isDragging.current = false;
        lastDragPosition.current = null;
        isPinching.current = false;
    }, []);

    // Mouse drag handlers
    const handleMouseDown = useCallback((e: React.MouseEvent) => {
        e.preventDefault();
        isDragging.current = true;
        setIsDraggingState(true);
        lastDragPosition.current = { x: e.clientX, y: e.clientY };
    }, []);

    const handleMouseMove = useCallback((e: React.MouseEvent) => {
        if (isDragging.current && lastDragPosition.current) {
            const deltaX = e.clientX - lastDragPosition.current.x;
            const deltaY = e.clientY - lastDragPosition.current.y;
            lastDragPosition.current = { x: e.clientX, y: e.clientY };
            setTransform(prev => ({ ...prev, x: prev.x + deltaX, y: prev.y + deltaY }));
        }
    }, []);

    const handleMouseUp = useCallback(() => {
        isDragging.current = false;
        setIsDraggingState(false);
        lastDragPosition.current = null;
    }, []);

    // Double tap to reset zoom
    const lastTapTime = useRef(0);
    const handleDoubleTap = useCallback(() => {
        // Don't trigger double tap right after pinching
        if (isPinching.current) return;

        const now = Date.now();
        if (now - lastTapTime.current < 300) {
            // Double tap - toggle zoom
            if (scale > 1) {
                setTransform({ scale: 1, x: 0, y: 0 });
            } else {
                setTransform(prev => ({ ...prev, scale: 2 }));
            }
        }
        lastTapTime.current = now;
    }, [scale]);

    // Handle keyboard navigation
    useEffect(() => {
        const handleKeyDown = (e: KeyboardEvent) => {
            switch (e.key) {
                case 'Escape':
                    handleClose();
                    break;
                case 'ArrowLeft':
                    handlePrev();
                    break;
                case 'ArrowRight':
                    handleNext();
                    break;
            }
        };

        window.addEventListener('keydown', handleKeyDown);
        return () => window.removeEventListener('keydown', handleKeyDown);
    }, [handleClose, handlePrev, handleNext]);

    const handleNavigateToThread = useCallback(() => {
        if (imageMetadata?.threadId && window.lightboxWindow?.navigateToThread) {
            window.lightboxWindow.navigateToThread(imageMetadata.threadId);
        }
    }, [imageMetadata]);

    const handleDownload = async () => {
        if (!imageUrl) return;
        try {
            const response = await fetch(imageUrl);
            const blob = await response.blob();
            const url = URL.createObjectURL(blob);
            const extension = blob.type.split('/')[1]?.split('+')[0] || 'png';
            const filename = imageMetadata?.filename || `image-${Date.now()}.${extension}`;

            const link = document.createElement('a');
            link.href = url;
            link.download = filename;
            document.body.appendChild(link);
            link.click();
            document.body.removeChild(link);
            URL.revokeObjectURL(url);
        } catch (error) {
            console.error('Download failed:', error);
        }
    };

    const handleCopy = async () => {
        if (!imageUrl) return;
        try {
            const success = await copyImageFromUrlToClipboard(imageUrl);
            if (success) {
                setCopySuccess(true);
                setTimeout(() => setCopySuccess(false), 1500);
            }
        } catch (error) {
            console.error('Copy failed:', error);
        }
    };

    return (
        <div className={`lightbox-shell h-screen bg-transparent flex flex-col relative overflow-hidden ${isMac ? 'rounded-[var(--window-radius)]' : ''}`}>
            {/* Background layer for transparent windows */}
            <div className={`absolute inset-0 bg-black/95 ${isMac ? 'rounded-[var(--window-radius)]' : ''}`} />

            {/* Header */}
            <div className="flex items-center justify-between px-4 py-3 bg-black/50 relative z-10" style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}>
                <div className="flex items-center gap-4" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    <span className="text-white/70 text-sm">
                        {images.length > 0 ? `${currentIndex + 1} / ${totalCount || images.length}` : '-'}
                        {isLoadingMore && ' ...'}
                    </span>
                    {imageMetadata?.threadTitle && (
                        <button className="text-white/70 hover:text-white text-sm flex items-center gap-1 transition-colors" onClick={handleNavigateToThread}>
                            <ExternalLink className="w-3.5 h-3.5" />
                            {imageMetadata.threadTitle}
                        </button>
                    )}
                </div>
                <div className="flex items-center gap-2" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    {canAnnotate && !annotateMode && (
                        <Button
                            size="sm"
                            variant="ghost"
                            className="text-white/80 hover:text-white hover:bg-white/10 gap-1.5 h-8"
                            onClick={() => setAnnotateMode(true)}
                            title={imageMetadata?.herdrChat ? t('herdr.annotate.title') : t('chat.imageAnnotate.buttonTitle')}
                        >
                            <Wand2 className="w-4 h-4" />
                            <span className="text-sm">{imageMetadata?.herdrChat ? t('herdr.annotate.action') : t('chat.imageAnnotate.button')}</span>
                        </Button>
                    )}
                    <Button
                        size="icon"
                        variant="ghost"
                        className="text-white/70 hover:text-white hover:bg-white/10"
                        onClick={handleCopy}
                        disabled={!imageUrl}
                        title={t('chat.imageMenu.copyImage')}
                    >
                        {copySuccess ? <Check className="w-4 h-4" /> : <Copy className="w-4 h-4" />}
                    </Button>
                    <Button
                        size="icon"
                        variant="ghost"
                        className="text-white/70 hover:text-white hover:bg-white/10"
                        onClick={handleDownload}
                        disabled={!imageUrl}
                        title={t('chat.imageMenu.saveImage')}
                    >
                        <Download className="w-4 h-4" />
                    </Button>
                    {isMac ? (
                        <Button size="icon" variant="ghost" className="text-white/70 hover:text-white hover:bg-white/10" onClick={handleClose}>
                            <X className="w-4 h-4" />
                        </Button>
                    ) : (
                        <WindowControls />
                    )}
                </div>
            </div>

            {/* Image container */}
            <div
                ref={imageContainerRef}
                className="flex-1 min-h-0 flex items-center justify-center p-4 relative z-10 overflow-hidden"
                style={{ touchAction: 'none' }}
                onWheel={handleWheel}
                onTouchStart={handleTouchStart}
                onTouchMove={handleTouchMove}
                onTouchEnd={handleTouchEnd}
                onMouseDown={handleMouseDown}
                onMouseMove={handleMouseMove}
                onMouseUp={handleMouseUp}
                onMouseLeave={handleMouseUp}
                onClick={handleDoubleTap}
            >
                {/* Previous button */}
                {images.length > 1 && (
                    <Button
                        size="icon"
                        variant="ghost"
                        className="absolute left-4 z-10 text-white/70 hover:text-white hover:bg-white/10 w-12 h-12"
                        onClick={e => {
                            e.stopPropagation();
                            handlePrev();
                        }}
                    >
                        <ChevronLeft className="w-8 h-8" />
                    </Button>
                )}

                {/* Image */}
                {loadError ? (
                    <div className="text-center text-white/60 text-sm">{loadError}</div>
                ) : isLoading || !imageUrl ? (
                    <div className="flex items-center justify-center">
                        <div className="animate-spin rounded-full h-8 w-8 border-b-2 border-white"></div>
                    </div>
                ) : (
                    <img
                        src={imageUrl}
                        alt={imageMetadata?.filename || 'Image'}
                        className="max-w-[calc(100%-120px)] max-h-full object-contain rounded-lg select-none"
                        style={{
                            transform: `scale(${scale}) translate(${position.x / scale}px, ${position.y / scale}px)`,
                            transition: scale === 1 ? 'transform 0.2s ease-out' : 'none',
                            cursor: isDraggingState ? 'grabbing' : 'grab',
                            willChange: 'transform',
                        }}
                        draggable={false}
                        onError={() => {
                            setImageUrl(null);
                            setLoadError('Failed to load image');
                        }}
                    />
                )}

                {/* Next button */}
                {images.length > 1 && (
                    <Button
                        size="icon"
                        variant="ghost"
                        className="absolute right-4 z-10 text-white/70 hover:text-white hover:bg-white/10 w-12 h-12"
                        onClick={e => {
                            e.stopPropagation();
                            handleNext();
                        }}
                    >
                        <ChevronRight className="w-8 h-8" />
                    </Button>
                )}
            </div>

            {/* ── Annotate-to-edit overlay ─────────────────────────────────── */}
            {annotateMode && imageUrl && (
                <div className="absolute inset-0 z-40 flex flex-col bg-black/95">
                    {/* Toolbar */}
                    <div className="flex items-center gap-2 px-4 py-2 bg-black/60 flex-wrap" style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}>
                        <div className="flex items-center gap-1.5 flex-wrap" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                            {ANNO_TOOLS.map(({ tool, Icon, labelKey }) => (
                                <button
                                    key={tool}
                                    onClick={() => setAnnoTool(tool)}
                                    title={t(`chat.imageAnnotate.tool.${labelKey}`)}
                                    className={`flex items-center justify-center w-8 h-8 rounded-md transition-colors ${
                                        annoTool === tool ? 'bg-white/90 text-black' : 'text-white/70 hover:text-white hover:bg-white/10'
                                    }`}
                                >
                                    <Icon className="w-4 h-4" />
                                </button>
                            ))}
                            <div className="w-px h-5 bg-white/20 mx-1" />
                            {ANNO_COLORS.map(c => (
                                <button
                                    key={c}
                                    onClick={() => setAnnoColor(c)}
                                    title={t('chat.imageAnnotate.color')}
                                    className={`w-6 h-6 rounded-full border-2 transition-transform ${annoColor === c ? 'scale-110 border-white' : 'border-white/30 hover:scale-105'}`}
                                    style={{ backgroundColor: c }}
                                />
                            ))}
                            <div className="w-px h-5 bg-white/20 mx-1" />
                            <button
                                onClick={() => annotatorRef.current?.undo()}
                                disabled={!annoState.canUndo}
                                title={t('chat.imageAnnotate.undo')}
                                className="flex items-center justify-center w-8 h-8 rounded-md text-white/70 hover:text-white hover:bg-white/10 disabled:opacity-30 disabled:hover:bg-transparent"
                            >
                                <Undo2 className="w-4 h-4" />
                            </button>
                            <button
                                onClick={() => annotatorRef.current?.redo()}
                                disabled={!annoState.canRedo}
                                title={t('chat.imageAnnotate.redo')}
                                className="flex items-center justify-center w-8 h-8 rounded-md text-white/70 hover:text-white hover:bg-white/10 disabled:opacity-30 disabled:hover:bg-transparent"
                            >
                                <Redo2 className="w-4 h-4" />
                            </button>
                            <button
                                onClick={() => annotatorRef.current?.clear()}
                                disabled={annoState.regions.length === 0}
                                title={t('chat.imageAnnotate.clearAll')}
                                className="flex items-center justify-center w-8 h-8 rounded-md text-white/70 hover:text-white hover:bg-white/10 disabled:opacity-30 disabled:hover:bg-transparent"
                            >
                                <Trash2 className="w-4 h-4" />
                            </button>
                        </div>
                        <div className="flex-1" />
                        <button
                            onClick={exitAnnotate}
                            className="text-white/70 hover:text-white text-sm px-2 py-1 rounded-md hover:bg-white/10"
                            style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                        >
                            {t('chat.imageAnnotate.exit')}
                        </button>
                    </div>

                    {/* Canvas */}
                    <div className="relative flex-1 min-h-0 flex items-center justify-center p-4 overflow-hidden">
                        <ImageAnnotator
                            ref={annotatorRef}
                            imageUrl={imageUrl}
                            tool={annoTool}
                            color={annoColor}
                            onChange={setAnnoState}
                            className="max-w-full max-h-full"
                            regionPlaceholder={t('chat.imageAnnotate.regionPlaceholder')}
                            removeRegionLabel={t('chat.imageAnnotate.removeRegion')}
                        />
                        {/* Hint sits on the canvas (not the action bar) so adding the first region
                            doesn't change the bar's height and jolt the layout. */}
                        {annoState.regions.length === 0 && (
                            <div className="pointer-events-none absolute bottom-3 left-1/2 -translate-x-1/2 rounded-full bg-black/55 px-3.5 py-1.5 text-xs text-white/70 backdrop-blur-sm">
                                {t('chat.imageAnnotate.canvasHint')}
                            </div>
                        )}
                    </div>

                    {/* Slim action bar — each region's description now lives in a chip on the image. */}
                    <div className="px-4 py-3 bg-black/70">
                        <div className="flex items-center gap-3">
                            <input
                                value={overallNote}
                                onChange={e => setOverallNote(e.target.value)}
                                onKeyDown={e => {
                                    if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
                                        e.preventDefault();
                                        handleApplyEdit();
                                    }
                                }}
                                placeholder={t('chat.imageAnnotate.overallNotePlaceholder')}
                                className="flex-1 rounded-lg bg-white/8 text-white placeholder:text-white/35 text-sm px-3 py-2 outline-none focus:bg-white/12 border border-white/10"
                            />
                            <Button
                                onClick={handleApplyEdit}
                                disabled={isApplying || (labeledCount === 0 && !overallNote.trim())}
                                className="h-10 gap-1.5 bg-white text-black hover:bg-white/90 disabled:opacity-40"
                                title={
                                    labeledCount === 0 && !overallNote.trim()
                                        ? t('chat.imageAnnotate.applyDisabledHint')
                                        : t('chat.imageAnnotate.applyShortcut')
                                }
                            >
                                {isApplying ? <Loader2 className="w-4 h-4 animate-spin" /> : <Wand2 className="w-4 h-4" />}
                                {imageMetadata?.herdrChat ? t('herdr.annotate.add') : t('chat.imageAnnotate.apply')}
                                {labeledCount > 0 ? ` (${labeledCount})` : ''}
                            </Button>
                        </div>
                    </div>
                </div>
            )}

            {/* Footer info */}
            {imageMetadata?.createdAt && (
                <div className="px-4 py-2 bg-black/50 text-center relative z-10">
                    <span className="text-white/50 text-xs">{new Date(imageMetadata.createdAt).toLocaleString()}</span>
                </div>
            )}
        </div>
    );
}
