import React, { memo, useState, useEffect, useRef, useCallback, useContext } from 'react';
import { ZoomIn, ZoomOut, RotateCcw, Loader2, Move, Wand2 } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks';
import { ArtifactWorkspaceContext } from '@/contexts/artifactWorkspaceContextDef';

interface ImagePreviewProps {
    src: string;
    filePath: string;
}

export const ImagePreview = memo(function ImagePreview({ src, filePath }: ImagePreviewProps) {
    const [scale, setScale] = useState(1);
    const [position, setPosition] = useState({ x: 0, y: 0 });
    const [isReady, setIsReady] = useState(false); // True after fit scale is calculated
    const [error, setError] = useState<string | null>(null);
    const [isDragging, setIsDragging] = useState(false);

    const containerRef = useRef<HTMLDivElement>(null);
    const imageRef = useRef<HTMLImageElement>(null);
    const dragStartRef = useRef({ x: 0, y: 0 });
    const positionStartRef = useRef({ x: 0, y: 0 });

    const { t } = useI18n();
    const workspaceCtx = useContext(ArtifactWorkspaceContext);
    const canAnnotate = !!workspaceCtx?.threadId && typeof window !== 'undefined' && !!window.lightboxWindow?.open;

    // Annotate-to-edit: hand the previewed image to the lightbox in annotate mode (the full-screen
    // annotation surface). It flattens the marks + sends the edit back to this thread.
    const openAnnotate = useCallback(() => {
        const threadId = workspaceCtx?.threadId;
        if (!threadId || !window.lightboxWindow?.open) return;
        const filename = filePath.split(/[/\\]/).pop() || 'image';
        const extMatch = filename.toLowerCase().match(/\.(png|jpe?g|gif|webp|bmp|svg)$/);
        const mediaType = extMatch ? `image/${extMatch[1] === 'jpg' ? 'jpeg' : extMatch[1]}` : 'image/png';
        window.lightboxWindow
            .open({ images: [{ id: filePath, url: src, threadId, mediaType, filename }], currentIndex: 0, annotate: true })
            .catch(() => {});
    }, [workspaceCtx, src, filePath]);

    // Calculate scale to fit image within container
    const calculateFitScale = useCallback(() => {
        const container = containerRef.current;
        const image = imageRef.current;
        if (!container || !image) return 1;

        const containerRect = container.getBoundingClientRect();
        const imageWidth = image.naturalWidth;
        const imageHeight = image.naturalHeight;

        if (imageWidth === 0 || imageHeight === 0) return 1;

        // Add some padding (10px on each side)
        const availableWidth = containerRect.width - 20;
        const availableHeight = containerRect.height - 20;

        const scaleX = availableWidth / imageWidth;
        const scaleY = availableHeight / imageHeight;

        // Use the smaller scale to ensure the image fits completely
        return Math.min(scaleX, scaleY, 1); // Cap at 1 to not upscale small images
    }, []);

    const handleZoomIn = () => setScale(s => Math.min(s + 0.25, 10));
    const handleZoomOut = () => setScale(s => Math.max(s - 0.25, 0.1));
    const handleReset = useCallback(() => {
        setScale(calculateFitScale());
        setPosition({ x: 0, y: 0 });
    }, [calculateFitScale]);

    // Reset state when src changes
    useEffect(() => {
        setIsReady(false);
        setError(null);
        setScale(1);
        setPosition({ x: 0, y: 0 });
    }, [src]);

    // Handle wheel event for pinch-to-zoom (trackpad) and scroll-to-zoom (mouse)
    const handleWheel = useCallback(
        (e: WheelEvent) => {
            // Pinch-to-zoom on trackpad sends wheel events with ctrlKey
            // Also support regular scroll wheel for zoom
            if (e.ctrlKey || e.metaKey) {
                e.preventDefault();

                const container = containerRef.current;
                if (!container) return;

                const rect = container.getBoundingClientRect();
                const mouseX = e.clientX - rect.left;
                const mouseY = e.clientY - rect.top;

                // Calculate zoom
                const delta = -e.deltaY * 0.01;
                const newScale = Math.min(Math.max(scale + delta * scale, 0.1), 10);
                const scaleFactor = newScale / scale;

                // Zoom towards mouse position
                const centerX = rect.width / 2;
                const centerY = rect.height / 2;
                const offsetX = mouseX - centerX - position.x;
                const offsetY = mouseY - centerY - position.y;

                const newX = position.x - offsetX * (scaleFactor - 1);
                const newY = position.y - offsetY * (scaleFactor - 1);

                setScale(newScale);
                setPosition({ x: newX, y: newY });
            }
        },
        [scale, position]
    );

    // Attach wheel event with passive: false to allow preventDefault
    useEffect(() => {
        const container = containerRef.current;
        if (!container) return;

        container.addEventListener('wheel', handleWheel, { passive: false });
        return () => container.removeEventListener('wheel', handleWheel);
    }, [handleWheel]);

    // Mouse drag handlers
    const handleMouseDown = useCallback(
        (e: React.MouseEvent) => {
            if (e.button !== 0) return; // Only left click
            e.preventDefault();

            setIsDragging(true);
            dragStartRef.current = { x: e.clientX, y: e.clientY };
            positionStartRef.current = { x: position.x, y: position.y };
        },
        [position]
    );

    const handleMouseMove = useCallback(
        (e: MouseEvent) => {
            if (!isDragging) return;

            const dx = e.clientX - dragStartRef.current.x;
            const dy = e.clientY - dragStartRef.current.y;

            setPosition({
                x: positionStartRef.current.x + dx,
                y: positionStartRef.current.y + dy,
            });
        },
        [isDragging]
    );

    const handleMouseUp = useCallback(() => {
        setIsDragging(false);
    }, []);

    // Global mouse events for drag
    useEffect(() => {
        if (isDragging) {
            window.addEventListener('mousemove', handleMouseMove);
            window.addEventListener('mouseup', handleMouseUp);
            return () => {
                window.removeEventListener('mousemove', handleMouseMove);
                window.removeEventListener('mouseup', handleMouseUp);
            };
        }
    }, [isDragging, handleMouseMove, handleMouseUp]);

    // Touch handlers for pinch-to-zoom
    const touchesRef = useRef<{ distance: number; scale: number; center: { x: number; y: number } } | null>(null);

    const getTouchDistance = (touches: React.TouchList) => {
        if (touches.length < 2) return 0;
        const dx = touches[0].clientX - touches[1].clientX;
        const dy = touches[0].clientY - touches[1].clientY;
        return Math.sqrt(dx * dx + dy * dy);
    };

    const getTouchCenter = (touches: React.TouchList) => {
        if (touches.length < 2)
            return {
                x: touches[0]?.clientX || 0,
                y: touches[0]?.clientY || 0,
            };
        return {
            x: (touches[0].clientX + touches[1].clientX) / 2,
            y: (touches[0].clientY + touches[1].clientY) / 2,
        };
    };

    const handleTouchStart = useCallback(
        (e: React.TouchEvent) => {
            if (e.touches.length === 2) {
                e.preventDefault();
                touchesRef.current = {
                    distance: getTouchDistance(e.touches),
                    scale: scale,
                    center: getTouchCenter(e.touches),
                };
            } else if (e.touches.length === 1) {
                // Single touch for panning
                dragStartRef.current = { x: e.touches[0].clientX, y: e.touches[0].clientY };
                positionStartRef.current = { x: position.x, y: position.y };
                setIsDragging(true);
            }
        },
        [scale, position]
    );

    const handleTouchMove = useCallback(
        (e: React.TouchEvent) => {
            if (e.touches.length === 2 && touchesRef.current) {
                e.preventDefault();
                const newDistance = getTouchDistance(e.touches);
                const scaleFactor = newDistance / touchesRef.current.distance;
                const newScale = Math.min(Math.max(touchesRef.current.scale * scaleFactor, 0.1), 10);

                const container = containerRef.current;
                if (!container) return;

                const rect = container.getBoundingClientRect();
                const newCenter = getTouchCenter(e.touches);
                const centerX = rect.width / 2;
                const centerY = rect.height / 2;

                // Calculate position adjustment for zoom towards pinch center
                const oldCenter = touchesRef.current.center;
                const panX = newCenter.x - oldCenter.x;
                const panY = newCenter.y - oldCenter.y;

                const offsetX = oldCenter.x - rect.left - centerX - position.x;
                const offsetY = oldCenter.y - rect.top - centerY - position.y;
                const actualScaleFactor = newScale / scale;

                setScale(newScale);
                setPosition({
                    x: position.x - offsetX * (actualScaleFactor - 1) + panX,
                    y: position.y - offsetY * (actualScaleFactor - 1) + panY,
                });
            } else if (e.touches.length === 1 && isDragging) {
                const dx = e.touches[0].clientX - dragStartRef.current.x;
                const dy = e.touches[0].clientY - dragStartRef.current.y;

                setPosition({
                    x: positionStartRef.current.x + dx,
                    y: positionStartRef.current.y + dy,
                });
            }
        },
        [isDragging, position, scale]
    );

    const handleTouchEnd = useCallback(() => {
        touchesRef.current = null;
        setIsDragging(false);
    }, []);

    if (error) {
        return (
            <div className="flex items-center justify-center h-full text-muted-foreground">
                <p>Failed to load image: {error}</p>
            </div>
        );
    }

    return (
        <div className="flex flex-col h-full">
            {/* Zoom controls */}
            <div className="flex items-center justify-center gap-2 p-2 border-b border-border/50">
                <Button size="icon" variant="ghost" className="h-7 w-7" onClick={handleZoomOut}>
                    <ZoomOut className="size-3.5" />
                </Button>
                <span className="text-xs text-muted-foreground w-12 text-center">{Math.round(scale * 100)}%</span>
                <Button size="icon" variant="ghost" className="h-7 w-7" onClick={handleZoomIn}>
                    <ZoomIn className="size-3.5" />
                </Button>
                <Button size="icon" variant="ghost" className="h-7 w-7" onClick={handleReset}>
                    <RotateCcw className="size-3.5" />
                </Button>
                {canAnnotate && (
                    <>
                        <span className="mx-1 h-4 w-px bg-border/50" aria-hidden />
                        <Button size="sm" variant="ghost" className="h-7 gap-1.5 px-2" onClick={openAnnotate} title={t('chat.imageAnnotate.buttonTitle')}>
                            <Wand2 className="size-3.5" />
                            <span className="text-xs">{t('chat.imageAnnotate.button')}</span>
                        </Button>
                    </>
                )}
                <span className="text-xs text-muted-foreground/50 ml-2 hidden sm:flex items-center gap-1">
                    <Move className="size-3" />
                    Drag to pan
                </span>
            </div>

            {/* Image container */}
            <div
                ref={containerRef}
                className={cn('flex-1 overflow-hidden relative', isDragging ? 'cursor-grabbing' : 'cursor-grab')}
                onMouseDown={handleMouseDown}
                onTouchStart={handleTouchStart}
                onTouchMove={handleTouchMove}
                onTouchEnd={handleTouchEnd}
            >
                <div className="absolute inset-0 flex items-center justify-center">
                    {!isReady && <Loader2 className="size-8 animate-spin text-muted-foreground" />}
                    <img
                        ref={imageRef}
                        src={src}
                        alt={filePath}
                        draggable={false}
                        style={{
                            transform: `translate(${position.x}px, ${position.y}px) scale(${scale})`,
                            opacity: isReady ? 1 : 0,
                            transition: isDragging ? 'none' : 'opacity 0.2s',
                            userSelect: 'none',
                        }}
                        className="max-w-none"
                        onLoad={() => {
                            // Calculate fit scale after image loads
                            requestAnimationFrame(() => {
                                setScale(calculateFitScale());
                                // Wait for scale to be applied before showing image
                                requestAnimationFrame(() => {
                                    setIsReady(true);
                                });
                            });
                        }}
                        onError={() => {
                            setError('Could not load image');
                        }}
                    />
                </div>
            </div>
        </div>
    );
});
