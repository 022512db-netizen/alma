import { useState, useEffect, useCallback, useRef } from 'react';
import { X, ChevronLeft, ChevronRight, ExternalLink, Download, Copy, Check } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { useI18n } from '@/hooks';

interface GalleryImage {
    id: string;
    mediaType: string;
    filename?: string;
    threadId: string;
    threadTitle: string;
    messageId: string;
    partIndex: number;
    createdAt: string;
}

// Cache for loaded image data URLs (from API)
const imageUrlCache = new Map<string, string>();

// Cache for image metadata
const metadataCache = new Map<string, GalleryImage>();

// Flag to track if metadata has been fetched
let metadataFetched = false;
let metadataFetchPromise: Promise<void> | null = null;

// Fetch all metadata once and cache it
async function fetchAllMetadata(baseURL: string): Promise<void> {
    if (metadataFetched) return;
    if (metadataFetchPromise) return metadataFetchPromise;

    metadataFetchPromise = (async () => {
        try {
            const response = await fetch(`${baseURL}/api/gallery/images`);
            if (!response.ok) return;
            const images: GalleryImage[] = await response.json();
            images.forEach(img => metadataCache.set(img.id, img));
            metadataFetched = true;
        } catch {
            // ignore
        }
    })();

    return metadataFetchPromise;
}

// Get metadata from cache
function getMetadata(imageId: string): GalleryImage | null {
    return metadataCache.get(imageId) || null;
}

// Fetch image URL by id
async function fetchImageUrl(baseURL: string, imageId: string): Promise<string | null> {
    const cached = imageUrlCache.get(imageId);
    if (cached) return cached;

    try {
        const response = await fetch(`${baseURL}/api/gallery/images/${imageId}`);
        if (!response.ok) return null;
        const data = await response.json();
        if (data.url) {
            imageUrlCache.set(imageId, data.url);
            return data.url;
        }
        return null;
    } catch {
        return null;
    }
}

// Preload an image
async function preloadImage(baseURL: string, imageId: string): Promise<void> {
    await fetchImageUrl(baseURL, imageId);
}

export function LightboxWindow() {
    const { t } = useI18n();
    const [imageIds, setImageIds] = useState<string[]>([]);
    const [currentIndex, setCurrentIndex] = useState(0);
    const [imageUrl, setImageUrl] = useState<string | null>(null);
    const [imageMetadata, setImageMetadata] = useState<GalleryImage | null>(null);
    const [isLoading, setIsLoading] = useState(true);
    const [copySuccess, setCopySuccess] = useState(false);
    const [baseURL, setBaseURL] = useState<string>('');

    // Zoom state
    const [scale, setScale] = useState(1);
    const [position, setPosition] = useState({ x: 0, y: 0 });
    const [isDraggingState, setIsDraggingState] = useState(false);
    const imageContainerRef = useRef<HTMLDivElement>(null);
    const lastTouchDistance = useRef<number | null>(null);
    const lastTouchCenter = useRef<{ x: number; y: number } | null>(null);
    const isDragging = useRef(false);
    const lastDragPosition = useRef<{ x: number; y: number } | null>(null);

    // Reset zoom when image changes
    useEffect(() => {
        setScale(1);
        setPosition({ x: 0, y: 0 });
    }, [currentIndex]);

    // Parse URL params on mount
    useEffect(() => {
        const init = async () => {
            const info = await window.apiServer.getInfo();
            if (info.baseURL) {
                setBaseURL(info.baseURL);
            }

            const params = new URLSearchParams(window.location.search);
            const imageIdsParam = params.get('imageIds');
            const currentIndexParam = params.get('currentIndex');

            if (imageIdsParam) {
                try {
                    const ids = JSON.parse(imageIdsParam);
                    setImageIds(ids);
                } catch {
                    console.error('Failed to parse imageIds');
                }
            }

            if (currentIndexParam) {
                setCurrentIndex(parseInt(currentIndexParam, 10) || 0);
            }
        };

        init();
    }, []);

    // Listen for updates from main process
    useEffect(() => {
        if (!window.lightboxWindow?.onUpdate) return;

        const unsubscribe = window.lightboxWindow.onUpdate(params => {
            setImageIds(params.imageIds);
            setCurrentIndex(params.currentIndex);
        });

        return unsubscribe;
    }, []);

    // Fetch all metadata once on mount
    useEffect(() => {
        if (!baseURL) return;
        fetchAllMetadata(baseURL);
    }, [baseURL]);

    // Update current image when index changes - instant if cached
    useEffect(() => {
        if (!baseURL || imageIds.length === 0) return;

        const currentImageId = imageIds[currentIndex];
        if (!currentImageId) return;

        // Check cache - show instantly if available
        const cachedUrl = imageUrlCache.get(currentImageId);
        const cachedMetadata = getMetadata(currentImageId);

        if (cachedUrl) {
            // Have cached URL - show immediately
            setImageUrl(cachedUrl);
            setIsLoading(false);
            if (cachedMetadata) {
                setImageMetadata(cachedMetadata);
            }
        } else {
            // No cache - need to fetch
            setIsLoading(true);

            fetchImageUrl(baseURL, currentImageId).then(url => {
                if (url && imageIds[currentIndex] === currentImageId) {
                    setImageUrl(url);
                    setIsLoading(false);
                }
            });
        }

        // Update metadata when available (non-blocking)
        if (!cachedMetadata) {
            fetchAllMetadata(baseURL).then(() => {
                const metadata = getMetadata(currentImageId);
                if (metadata && imageIds[currentIndex] === currentImageId) {
                    setImageMetadata(metadata);
                }
            });
        }
    }, [baseURL, imageIds, currentIndex]);

    // Preload adjacent images
    useEffect(() => {
        if (!baseURL || imageIds.length <= 1) return;

        const prevIndex = currentIndex === 0 ? imageIds.length - 1 : currentIndex - 1;
        const nextIndex = currentIndex === imageIds.length - 1 ? 0 : currentIndex + 1;

        const prevImageId = imageIds[prevIndex];
        const nextImageId = imageIds[nextIndex];

        // Preload in background
        if (prevImageId && !imageUrlCache.has(prevImageId)) {
            preloadImage(baseURL, prevImageId);
        }
        if (nextImageId && !imageUrlCache.has(nextImageId)) {
            preloadImage(baseURL, nextImageId);
        }
    }, [baseURL, imageIds, currentIndex]);

    const handleClose = useCallback(() => {
        if (window.lightboxWindow?.close) {
            window.lightboxWindow.close();
        } else {
            window.close();
        }
    }, []);

    const handlePrev = useCallback(() => {
        setCurrentIndex(prev => (prev === 0 ? imageIds.length - 1 : prev - 1));
    }, [imageIds.length]);

    const handleNext = useCallback(() => {
        setCurrentIndex(prev => (prev === imageIds.length - 1 ? 0 : prev + 1));
    }, [imageIds.length]);

    // Zoom handlers
    const handleWheel = useCallback((e: React.WheelEvent) => {
        e.preventDefault();
        const delta = e.deltaY > 0 ? 0.9 : 1.1;
        setScale(prev => Math.min(Math.max(prev * delta, 0.5), 5));
    }, []);

    const handleTouchStart = useCallback(
        (e: React.TouchEvent) => {
            if (e.touches.length === 2) {
                // Pinch start
                const touch1 = e.touches[0];
                const touch2 = e.touches[1];
                const distance = Math.hypot(touch2.clientX - touch1.clientX, touch2.clientY - touch1.clientY);
                lastTouchDistance.current = distance;
                lastTouchCenter.current = {
                    x: (touch1.clientX + touch2.clientX) / 2,
                    y: (touch1.clientY + touch2.clientY) / 2,
                };
            } else if (e.touches.length === 1 && scale > 1) {
                // Pan start (only when zoomed in)
                isDragging.current = true;
                lastDragPosition.current = { x: e.touches[0].clientX, y: e.touches[0].clientY };
            }
        },
        [scale]
    );

    const handleTouchMove = useCallback(
        (e: React.TouchEvent) => {
            if (e.touches.length === 2 && lastTouchDistance.current !== null) {
                // Pinch zoom
                const touch1 = e.touches[0];
                const touch2 = e.touches[1];
                const distance = Math.hypot(touch2.clientX - touch1.clientX, touch2.clientY - touch1.clientY);
                const delta = distance / lastTouchDistance.current;
                lastTouchDistance.current = distance;
                setScale(prev => Math.min(Math.max(prev * delta, 0.5), 5));
            } else if (e.touches.length === 1 && isDragging.current && lastDragPosition.current && scale > 1) {
                // Pan
                const deltaX = e.touches[0].clientX - lastDragPosition.current.x;
                const deltaY = e.touches[0].clientY - lastDragPosition.current.y;
                lastDragPosition.current = { x: e.touches[0].clientX, y: e.touches[0].clientY };
                setPosition(prev => ({ x: prev.x + deltaX, y: prev.y + deltaY }));
            }
        },
        [scale]
    );

    const handleTouchEnd = useCallback(() => {
        lastTouchDistance.current = null;
        lastTouchCenter.current = null;
        isDragging.current = false;
        lastDragPosition.current = null;
    }, []);

    // Mouse drag handlers
    const handleMouseDown = useCallback(
        (e: React.MouseEvent) => {
            if (scale > 1) {
                e.preventDefault();
                isDragging.current = true;
                setIsDraggingState(true);
                lastDragPosition.current = { x: e.clientX, y: e.clientY };
            }
        },
        [scale]
    );

    const handleMouseMove = useCallback(
        (e: React.MouseEvent) => {
            if (isDragging.current && lastDragPosition.current && scale > 1) {
                const deltaX = e.clientX - lastDragPosition.current.x;
                const deltaY = e.clientY - lastDragPosition.current.y;
                lastDragPosition.current = { x: e.clientX, y: e.clientY };
                setPosition(prev => ({ x: prev.x + deltaX, y: prev.y + deltaY }));
            }
        },
        [scale]
    );

    const handleMouseUp = useCallback(() => {
        isDragging.current = false;
        setIsDraggingState(false);
        lastDragPosition.current = null;
    }, []);

    // Double tap to reset zoom
    const lastTapTime = useRef(0);
    const handleDoubleTap = useCallback(() => {
        const now = Date.now();
        if (now - lastTapTime.current < 300) {
            // Double tap - toggle zoom
            if (scale > 1) {
                setScale(1);
                setPosition({ x: 0, y: 0 });
            } else {
                setScale(2);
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
        if (imageMetadata && window.lightboxWindow?.navigateToThread) {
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
            const response = await fetch(imageUrl);
            const blob = await response.blob();

            const objectUrl = URL.createObjectURL(blob);
            const pngBlob = await new Promise<Blob>((resolve, reject) => {
                const img = new Image();
                img.onload = () => {
                    URL.revokeObjectURL(objectUrl);
                    const canvas = document.createElement('canvas');
                    canvas.width = img.naturalWidth;
                    canvas.height = img.naturalHeight;
                    const ctx = canvas.getContext('2d');
                    if (!ctx) {
                        reject(new Error('Failed to get canvas context'));
                        return;
                    }
                    ctx.drawImage(img, 0, 0);
                    canvas.toBlob(
                        result => {
                            if (result) {
                                resolve(result);
                            } else {
                                reject(new Error('Failed to convert image to PNG'));
                            }
                        },
                        'image/png',
                        1.0
                    );
                };
                img.onerror = () => {
                    URL.revokeObjectURL(objectUrl);
                    reject(new Error('Failed to load image'));
                };
                img.src = objectUrl;
            });

            const clipboardItem = new ClipboardItem({ 'image/png': pngBlob });
            await navigator.clipboard.write([clipboardItem]);

            setCopySuccess(true);
            setTimeout(() => setCopySuccess(false), 1500);
        } catch (error) {
            console.error('Copy failed:', error);
        }
    };

    return (
        <div className="lightbox-shell h-screen bg-black/95 flex flex-col relative rounded-[26px] overflow-hidden">
            {/* Header */}
            <div className="flex items-center justify-between px-4 py-3 bg-black/50" style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}>
                <div className="flex items-center gap-4" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    <span className="text-white/70 text-sm">{imageIds.length > 0 ? `${currentIndex + 1} / ${imageIds.length}` : '-'}</span>
                    {imageMetadata && (
                        <button className="text-white/70 hover:text-white text-sm flex items-center gap-1 transition-colors" onClick={handleNavigateToThread}>
                            <ExternalLink className="w-3.5 h-3.5" />
                            {imageMetadata.threadTitle}
                        </button>
                    )}
                </div>
                <div className="flex items-center gap-2" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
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
                    <Button size="icon" variant="ghost" className="text-white/70 hover:text-white hover:bg-white/10" onClick={handleClose}>
                        <X className="w-4 h-4" />
                    </Button>
                </div>
            </div>

            {/* Image container */}
            <div
                ref={imageContainerRef}
                className="flex-1 min-h-0 flex items-center justify-center p-4 relative overflow-hidden"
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
                {imageIds.length > 1 && (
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
                {isLoading || !imageUrl ? (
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
                            cursor: isDraggingState ? 'grabbing' : scale > 1 ? 'grab' : 'default',
                        }}
                        draggable={false}
                    />
                )}

                {/* Next button */}
                {imageIds.length > 1 && (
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

            {/* Footer info */}
            {imageMetadata && (
                <div className="px-4 py-2 bg-black/50 text-center">
                    <span className="text-white/50 text-xs">{new Date(imageMetadata.createdAt).toLocaleString()}</span>
                </div>
            )}
        </div>
    );
}
