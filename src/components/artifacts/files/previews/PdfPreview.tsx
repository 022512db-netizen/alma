import React, { memo, useState, useCallback, useEffect, useRef } from 'react';
import { Document, Page, pdfjs } from 'react-pdf';
import { ChevronLeft, ChevronRight, ZoomIn, ZoomOut, RotateCcw, Loader2, Move } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import 'react-pdf/dist/Page/AnnotationLayer.css';
import 'react-pdf/dist/Page/TextLayer.css';

// Configure PDF.js worker using Vite's URL import
import pdfjsWorker from 'pdfjs-dist/build/pdf.worker.min.mjs?url';
pdfjs.GlobalWorkerOptions.workerSrc = pdfjsWorker;

interface PdfPreviewProps {
    src: string;
    filePath: string;
}

// Remember the page each PDF was left on, so reopening it (or restarting / updating
// Alma) continues where the reader stopped instead of jumping back to page 1.
const pageStorageKey = (filePath: string) => `alma:pdf-page:${filePath}`;

function readSavedPage(filePath: string): number {
    try {
        const page = Number(localStorage.getItem(pageStorageKey(filePath)));
        return Number.isInteger(page) && page > 0 ? page : 1;
    } catch {
        return 1;
    }
}

export const PdfPreview = memo(function PdfPreview({ src, filePath }: PdfPreviewProps) {
    const [numPages, setNumPages] = useState<number>(0);
    const [pageNumber, setPageNumber] = useState(1);
    const [scale, setScale] = useState(1.0);
    const [position, setPosition] = useState({ x: 0, y: 0 });
    const [isLoading, setIsLoading] = useState(true);
    const [error, setError] = useState<string | null>(null);
    const [isDragging, setIsDragging] = useState(false);

    const containerRef = useRef<HTMLDivElement>(null);
    const dragStartRef = useRef({ x: 0, y: 0 });
    const positionStartRef = useRef({ x: 0, y: 0 });
    // The file whose document has loaded; page changes are only saved for it.
    const loadedPathRef = useRef<string | null>(null);

    const onDocumentLoadSuccess = useCallback(
        ({ numPages }: { numPages: number }) => {
            setNumPages(numPages);
            setPageNumber(Math.min(readSavedPage(filePath), numPages));
            loadedPathRef.current = filePath;
            setIsLoading(false);
        },
        [filePath]
    );

    const onDocumentLoadError = useCallback((error: Error) => {
        setError(error.message);
        setIsLoading(false);
    }, []);

    const goToPrevPage = () => {
        setPageNumber(p => Math.max(1, p - 1));
        setPosition({ x: 0, y: 0 }); // Reset position on page change
    };
    const goToNextPage = () => {
        setPageNumber(p => Math.min(numPages, p + 1));
        setPosition({ x: 0, y: 0 }); // Reset position on page change
    };
    const handleZoomIn = () => setScale(s => Math.min(s + 0.25, 5));
    const handleZoomOut = () => setScale(s => Math.max(s - 0.25, 0.25));
    const handleReset = () => {
        setScale(1);
        setPosition({ x: 0, y: 0 });
    };

    // Reset state when src changes
    useEffect(() => {
        loadedPathRef.current = null;
        setPosition({ x: 0, y: 0 });
        setScale(1);
        setPageNumber(1);
        setNumPages(0);
        setIsLoading(true);
        setError(null);
    }, [src]);

    useEffect(() => {
        if (loadedPathRef.current !== filePath) return;
        try {
            localStorage.setItem(pageStorageKey(filePath), String(pageNumber));
        } catch {
            // Storage unavailable: the page just isn't remembered.
        }
    }, [filePath, pageNumber]);

    // Handle wheel event for pinch-to-zoom (trackpad) and scroll-to-zoom (mouse)
    const handleWheel = useCallback(
        (e: WheelEvent) => {
            if (e.ctrlKey || e.metaKey) {
                e.preventDefault();

                const container = containerRef.current;
                if (!container) return;

                const rect = container.getBoundingClientRect();
                const mouseX = e.clientX - rect.left;
                const mouseY = e.clientY - rect.top;

                // Calculate zoom
                const delta = -e.deltaY * 0.01;
                const newScale = Math.min(Math.max(scale + delta * scale, 0.25), 5);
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
                const newScale = Math.min(Math.max(touchesRef.current.scale * scaleFactor, 0.25), 5);

                const container = containerRef.current;
                if (!container) return;

                const rect = container.getBoundingClientRect();
                const newCenter = getTouchCenter(e.touches);
                const centerX = rect.width / 2;
                const centerY = rect.height / 2;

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
            <div className="flex items-center justify-center h-full text-destructive">
                <p>Failed to load PDF: {error}</p>
            </div>
        );
    }

    return (
        <div className="flex flex-col h-full">
            {/* Toolbar */}
            <div className="flex items-center justify-between p-2 border-b border-border/50 gap-2">
                {/* Page navigation */}
                <div className="flex items-center gap-1">
                    <Button size="icon" variant="ghost" className="h-7 w-7" onClick={goToPrevPage} disabled={pageNumber <= 1}>
                        <ChevronLeft className="size-4" />
                    </Button>
                    <span className="text-xs text-muted-foreground min-w-[80px] text-center">
                        {pageNumber} / {numPages || '-'}
                    </span>
                    <Button size="icon" variant="ghost" className="h-7 w-7" onClick={goToNextPage} disabled={pageNumber >= numPages}>
                        <ChevronRight className="size-4" />
                    </Button>
                </div>

                {/* Zoom controls */}
                <div className="flex items-center gap-1">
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
                    <span className="text-xs text-muted-foreground/50 ml-2 hidden sm:flex items-center gap-1">
                        <Move className="size-3" />
                        Drag to pan
                    </span>
                </div>
            </div>

            {/* PDF container */}
            <div
                ref={containerRef}
                className={cn('flex-1 overflow-hidden relative', isDragging ? 'cursor-grabbing' : 'cursor-grab')}
                onMouseDown={handleMouseDown}
                onTouchStart={handleTouchStart}
                onTouchMove={handleTouchMove}
                onTouchEnd={handleTouchEnd}
            >
                <div className="absolute inset-0 flex items-center justify-center">
                    {isLoading && <Loader2 className="size-8 animate-spin text-muted-foreground" />}
                    <div
                        style={{
                            transform: `translate(${position.x}px, ${position.y}px)`,
                            transition: isDragging ? 'none' : 'transform 0.1s',
                        }}
                    >
                        <Document key={src} file={src} onLoadSuccess={onDocumentLoadSuccess} onLoadError={onDocumentLoadError} loading={null}>
                            <Page pageNumber={pageNumber} scale={scale} renderTextLayer={true} renderAnnotationLayer={true} />
                        </Document>
                    </div>
                </div>
            </div>
        </div>
    );
});
