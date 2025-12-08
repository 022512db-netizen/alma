import { useState, useEffect, useCallback, useMemo, useRef } from 'react';
import { X, ImageIcon, Loader2 } from 'lucide-react';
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

const PAGE_SIZE = 30;

// Cache for loaded image URLs
const imageUrlCache = new Map<string, string>();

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

// Convert data URL to Blob for better performance
function dataUrlToBlob(dataUrl: string): Blob | null {
    try {
        const [header, base64Data] = dataUrl.split(',');
        if (!header || !base64Data) return null;

        const mimeMatch = header.match(/data:([^;]+)/);
        const mimeType = mimeMatch ? mimeMatch[1] : 'image/png';

        const byteCharacters = atob(base64Data);
        const byteNumbers = new Array(byteCharacters.length);
        for (let i = 0; i < byteCharacters.length; i++) {
            byteNumbers[i] = byteCharacters.charCodeAt(i);
        }
        const byteArray = new Uint8Array(byteNumbers);
        return new Blob([byteArray], { type: mimeType });
    } catch {
        return null;
    }
}

// Lazy loading image component with Intersection Observer and on-demand URL fetching
const LazyImage = ({
    imageId,
    baseURL,
    alt,
    className,
    onClick,
    onLoad,
}: {
    imageId: string;
    baseURL: string;
    alt: string;
    className?: string;
    onClick?: (event: React.MouseEvent<HTMLImageElement>) => void;
    onLoad?: (event: React.SyntheticEvent<HTMLImageElement>) => void;
}) => {
    const [isInView, setIsInView] = useState(false);
    const [isLoaded, setIsLoaded] = useState(false);
    const [imageUrl, setImageUrl] = useState<string | null>(null);
    const [blobUrl, setBlobUrl] = useState<string | null>(null);
    const containerRef = useRef<HTMLDivElement>(null);
    const blobUrlRef = useRef<string | null>(null);

    // Intersection Observer for lazy loading
    useEffect(() => {
        const container = containerRef.current;
        if (!container) return;

        const observer = new IntersectionObserver(
            entries => {
                entries.forEach(entry => {
                    if (entry.isIntersecting) {
                        setIsInView(true);
                        observer.unobserve(container);
                    }
                });
            },
            {
                rootMargin: '200px',
                threshold: 0,
            }
        );

        observer.observe(container);

        return () => {
            observer.disconnect();
        };
    }, []);

    // Fetch image URL when in view
    useEffect(() => {
        if (!isInView) return;

        let cancelled = false;

        fetchImageUrl(baseURL, imageId).then(url => {
            if (!cancelled && url) {
                setImageUrl(url);
            }
        });

        return () => {
            cancelled = true;
        };
    }, [isInView, baseURL, imageId]);

    // Convert data URL to blob URL for better performance
    useEffect(() => {
        if (!imageUrl || !imageUrl.startsWith('data:')) return;

        let cancelled = false;

        const blob = dataUrlToBlob(imageUrl);
        if (blob) {
            const url = URL.createObjectURL(blob);

            const img = new Image();
            img.onload = () => {
                if (!cancelled) {
                    blobUrlRef.current = url;
                    setBlobUrl(url);
                }
            };
            img.onerror = () => {
                URL.revokeObjectURL(url);
            };
            img.src = url;

            return () => {
                cancelled = true;
                if (blobUrlRef.current !== url) {
                    URL.revokeObjectURL(url);
                }
            };
        }
    }, [imageUrl]);

    // Clean up blob URL on unmount
    useEffect(() => {
        return () => {
            if (blobUrlRef.current) {
                URL.revokeObjectURL(blobUrlRef.current);
                blobUrlRef.current = null;
            }
        };
    }, [imageId]);

    const displaySrc = blobUrl || imageUrl;

    const handleLoad = (event: React.SyntheticEvent<HTMLImageElement>) => {
        setIsLoaded(true);
        onLoad?.(event);
    };

    return (
        <div ref={containerRef} className="relative">
            {!displaySrc || !isLoaded ? <div className="w-full aspect-square bg-muted/50 animate-pulse rounded-lg" /> : null}
            {displaySrc && (
                <img
                    src={displaySrc}
                    alt={alt}
                    className={`${className} ${!isLoaded ? 'absolute inset-0 opacity-0' : ''}`}
                    onClick={onClick}
                    onLoad={handleLoad}
                />
            )}
        </div>
    );
};

// Masonry layout component
function MasonryGrid({ images, baseURL, onImageClick }: { images: GalleryImage[]; baseURL: string; onImageClick: (index: number) => void }) {
    const [columns, setColumns] = useState(4);
    const [imageHeights, setImageHeights] = useState<Map<string, number>>(new Map());
    const containerRef = useRef<HTMLDivElement>(null);

    // Update columns based on container width
    useEffect(() => {
        const updateColumns = () => {
            if (!containerRef.current) return;
            const width = containerRef.current.offsetWidth;
            if (width < 400) setColumns(1);
            else if (width < 600) setColumns(2);
            else if (width < 900) setColumns(3);
            else if (width < 1200) setColumns(4);
            else setColumns(5);
        };

        updateColumns();
        window.addEventListener('resize', updateColumns);
        return () => window.removeEventListener('resize', updateColumns);
    }, []);

    // Handle image load to get natural dimensions
    const handleImageLoad = useCallback((id: string, event: React.SyntheticEvent<HTMLImageElement>) => {
        const img = event.currentTarget;
        const aspectRatio = img.naturalHeight / img.naturalWidth;
        setImageHeights(prev => new Map(prev).set(id, aspectRatio));
    }, []);

    // Distribute images into columns for masonry layout
    const columnImages = useMemo(() => {
        const cols: Array<{ image: GalleryImage; index: number }[]> = Array.from({ length: columns }, () => []);
        const colHeights: number[] = Array(columns).fill(0);

        images.forEach((image, index) => {
            const shortestCol = colHeights.indexOf(Math.min(...colHeights));
            const aspectRatio = imageHeights.get(image.id) || 1;
            cols[shortestCol].push({ image, index });
            colHeights[shortestCol] += aspectRatio;
        });

        return cols;
    }, [images, columns, imageHeights]);

    return (
        <div ref={containerRef} className="flex gap-3 p-4">
            {columnImages.map((col, colIndex) => (
                <div key={colIndex} className="flex-1 flex flex-col gap-3">
                    {col.map(({ image, index }) => (
                        <div
                            key={image.id}
                            className="relative group cursor-pointer rounded-lg overflow-hidden bg-muted/30 hover:ring-2 hover:ring-primary/50 transition-all duration-200"
                            onClick={() => onImageClick(index)}
                        >
                            <LazyImage
                                imageId={image.id}
                                baseURL={baseURL}
                                alt={image.filename || 'Gallery image'}
                                className="w-full h-auto block"
                                onLoad={e => handleImageLoad(image.id, e)}
                            />
                            <div className="absolute inset-0 bg-gradient-to-t from-black/60 via-transparent to-transparent opacity-0 group-hover:opacity-100 transition-opacity duration-200 pointer-events-none" />
                            <div className="absolute bottom-0 left-0 right-0 p-2 text-white text-xs opacity-0 group-hover:opacity-100 transition-opacity duration-200 truncate pointer-events-none">
                                {image.threadTitle}
                            </div>
                        </div>
                    ))}
                </div>
            ))}
        </div>
    );
}

export function GalleryWindow() {
    const { t } = useI18n();
    const [images, setImages] = useState<GalleryImage[]>([]);
    const [isLoading, setIsLoading] = useState(true);
    const [isLoadingMore, setIsLoadingMore] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [baseURL, setBaseURL] = useState<string>('');
    const [hasMore, setHasMore] = useState(true);
    const loadMoreRef = useRef<HTMLDivElement>(null);
    const isLoadingRef = useRef(false);

    // Fetch images with pagination
    const fetchImages = useCallback(async (url: string, offset: number, append: boolean) => {
        if (isLoadingRef.current) return;
        isLoadingRef.current = true;

        try {
            if (append) {
                setIsLoadingMore(true);
            } else {
                setIsLoading(true);
            }
            setError(null);

            const response = await fetch(`${url}/api/gallery/images?limit=${PAGE_SIZE}&offset=${offset}`);
            if (!response.ok) {
                throw new Error('Failed to fetch gallery images');
            }

            const data = await response.json();

            if (data.images) {
                // New paginated response format
                if (append) {
                    setImages(prev => [...prev, ...data.images]);
                } else {
                    setImages(data.images);
                }
                setHasMore(data.hasMore);
            } else if (Array.isArray(data)) {
                // Legacy response format (all images at once)
                setImages(data);
                setHasMore(false);
            }
        } catch (err) {
            console.error('Error fetching gallery images:', err);
            setError(err instanceof Error ? err.message : 'Unknown error');
        } finally {
            setIsLoading(false);
            setIsLoadingMore(false);
            isLoadingRef.current = false;
        }
    }, []);

    // Initial fetch
    useEffect(() => {
        const init = async () => {
            try {
                const info = await window.apiServer.getInfo();
                if (!info.baseURL) {
                    throw new Error('API server not available');
                }
                setBaseURL(info.baseURL);
                fetchImages(info.baseURL, 0, false);
            } catch (err) {
                console.error('Error initializing gallery:', err);
                setError(err instanceof Error ? err.message : 'Unknown error');
                setIsLoading(false);
            }
        };
        init();
    }, [fetchImages]);

    // Load more when scrolling to bottom
    const loadMore = useCallback(() => {
        if (baseURL && hasMore && !isLoadingRef.current) {
            fetchImages(baseURL, images.length, true);
        }
    }, [baseURL, hasMore, images.length, fetchImages]);

    // Intersection observer for infinite scroll
    useEffect(() => {
        const target = loadMoreRef.current;
        if (!target) return;

        const observer = new IntersectionObserver(
            entries => {
                if (entries[0].isIntersecting && hasMore && !isLoading && !isLoadingMore) {
                    loadMore();
                }
            },
            { rootMargin: '200px', threshold: 0 }
        );

        observer.observe(target);
        return () => observer.disconnect();
    }, [hasMore, isLoading, isLoadingMore, loadMore]);

    // Handle image click - open lightbox in new window
    const handleImageClick = useCallback(
        (index: number) => {
            if (window.lightboxWindow) {
                window.lightboxWindow.open({ images, currentIndex: index }).catch(console.error);
            }
        },
        [images]
    );

    const handleCloseWindow = useCallback(() => {
        if (window.galleryWindow?.close) {
            window.galleryWindow.close();
        } else {
            window.close();
        }
    }, []);

    return (
        <div className="gallery-shell h-screen bg-slate-100 dark:bg-background flex flex-col relative rounded-[26px] overflow-hidden">
            {/* Header */}
            <div className="flex items-center justify-between px-6 py-4 border-b border-border" style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}>
                <div className="flex items-center gap-3">
                    <ImageIcon className="w-5 h-5 text-muted-foreground" />
                    <h1 className="text-lg font-semibold">{t('gallery.title')}</h1>
                    {!isLoading && images.length > 0 && <span className="text-sm text-muted-foreground">({images.length})</span>}
                </div>
                <Button
                    variant="ghost"
                    size="icon"
                    onClick={handleCloseWindow}
                    className="text-muted-foreground hover:text-foreground"
                    style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                >
                    <X className="w-4 h-4" />
                </Button>
            </div>

            {/* Content */}
            <div className="flex-1 overflow-y-auto">
                {isLoading ? (
                    <div className="flex items-center justify-center h-full">
                        <div className="text-center">
                            <div className="animate-spin rounded-full h-8 w-8 border-b-2 border-primary mx-auto mb-4"></div>
                            <p className="text-muted-foreground">{t('common.loading')}</p>
                        </div>
                    </div>
                ) : error ? (
                    <div className="flex items-center justify-center h-full">
                        <div className="text-center text-destructive">
                            <p>{error}</p>
                        </div>
                    </div>
                ) : images.length === 0 ? (
                    <div className="flex items-center justify-center h-full">
                        <div className="text-center text-muted-foreground">
                            <ImageIcon className="w-12 h-12 mx-auto mb-4 opacity-50" />
                            <p>{t('gallery.empty')}</p>
                        </div>
                    </div>
                ) : (
                    <>
                        <MasonryGrid images={images} baseURL={baseURL} onImageClick={handleImageClick} />
                        {/* Infinite scroll trigger and loading indicator */}
                        {hasMore && (
                            <div ref={loadMoreRef} className="flex items-center justify-center py-6">
                                {isLoadingMore ? (
                                    <div className="flex items-center gap-2 text-muted-foreground">
                                        <Loader2 className="w-5 h-5 animate-spin" />
                                        <span className="text-sm">{t('common.loading')}</span>
                                    </div>
                                ) : (
                                    /* Spacer for intersection observer */
                                    <div className="h-8" />
                                )}
                            </div>
                        )}
                    </>
                )}
            </div>
        </div>
    );
}
