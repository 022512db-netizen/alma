import { useState, useEffect, useCallback, useRef } from 'react';
import { Masonry } from 'masonic';
import { X, ImageIcon, Loader2 } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { useI18n } from '@/hooks';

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
    width?: number | null;
    height?: number | null;
    aspectRatio?: number | null;
    filePath?: string | null;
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

// Lazy loading image component with Intersection Observer and on-demand URL fetching
const LazyImage = ({
    imageId,
    baseURL,
    initialUrl,
    alt,
    className,
    onClick,
    onLoad,
}: {
    imageId: string;
    baseURL: string;
    initialUrl?: string | null;
    alt: string;
    className?: string;
    onClick?: (event: React.MouseEvent<HTMLImageElement>) => void;
    onLoad?: (event: React.SyntheticEvent<HTMLImageElement>) => void;
}) => {
    const [isLoaded, setIsLoaded] = useState(false);
    const [imageUrl, setImageUrl] = useState<string | null>(initialUrl ?? null);
    const containerRef = useRef<HTMLDivElement>(null);

    // Fetch URL immediately if not provided (masonic already virtualizes)
    useEffect(() => {
        if (imageUrl) return;

        let cancelled = false;
        fetchImageUrl(baseURL, imageId).then(url => {
            if (!cancelled && url) {
                setImageUrl(url);
            }
        });
        return () => {
            cancelled = true;
        };
    }, [baseURL, imageId, imageUrl]);

    const handleLoad = (event: React.SyntheticEvent<HTMLImageElement>) => {
        setIsLoaded(true);
        onLoad?.(event);
    };

    return (
        <div ref={containerRef} className="relative">
            {!imageUrl || !isLoaded ? <div className="w-full aspect-square bg-muted/50 animate-pulse rounded-lg" /> : null}
            {imageUrl && (
                <img
                    src={imageUrl}
                    alt={alt}
                    loading="lazy"
                    className={`${className} ${!isLoaded ? 'absolute inset-0 opacity-0' : ''}`}
                    onClick={onClick}
                    onLoad={handleLoad}
                />
            )}
        </div>
    );
};

// Masonry layout using masonic (virtualized, responsive)
function MasonryGrid({
    images,
    baseURL,
    onImageClick,
    onLoadMore,
    hasMore,
}: {
    images: GalleryImage[];
    baseURL: string;
    onImageClick: (index: number) => void;
    onLoadMore: () => void;
    hasMore: boolean;
}) {
    const onLoadMoreRef = useRef(onLoadMore);
    onLoadMoreRef.current = onLoadMore;

    const renderCard = useCallback(
        ({ data, index }: { data: GalleryImage; index: number }) => {
            const ratioValue = data.aspectRatio || (data.width && data.height ? data.width / data.height : 1);
            const aspectRatioStyle = data.width && data.height ? `${data.width} / ${data.height}` : `${ratioValue || 1}`;
            return (
                <div
                    className="relative group cursor-pointer rounded-lg overflow-hidden bg-muted/30 hover:ring-2 hover:ring-primary/50 transition-all duration-200"
                    style={{ aspectRatio: aspectRatioStyle }}
                    onClick={() => onImageClick(index)}
                >
                    <LazyImage
                        imageId={data.id}
                        baseURL={baseURL}
                        initialUrl={data.url}
                        alt={data.filename || 'Gallery image'}
                        className="w-full h-full object-cover block"
                    />
                    <div className="absolute inset-0 bg-gradient-to-t from-black/60 via-transparent to-transparent opacity-0 group-hover:opacity-100 transition-opacity duration-200 pointer-events-none" />
                    <div className="absolute bottom-0 left-0 right-0 p-2 text-white text-xs opacity-0 group-hover:opacity-100 transition-opacity duration-200 truncate pointer-events-none">
                        {data.threadTitle}
                    </div>
                </div>
            );
        },
        [baseURL, onImageClick]
    );

    // Trigger load more when rendering items near the end
    const handleRender = useCallback(
        (_startIndex: number, stopIndex: number, items: GalleryImage[]) => {
            // Load more when we're within 10 items of the end
            if (hasMore && stopIndex >= items.length - 10) {
                onLoadMoreRef.current();
            }
        },
        [hasMore]
    );

    return (
        <div className="p-4">
            <Masonry items={images} itemKey={item => item.id} columnGutter={12} overscanBy={5} render={renderCard} columnWidth={220} onRender={handleRender} />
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
        <div className="gallery-shell min-h-screen bg-slate-100 dark:bg-background relative rounded-[26px]">
            {/* Header - sticky at top */}
            <div
                className="sticky top-0 z-10 flex items-center justify-between px-6 py-4 border-b border-border bg-slate-100 dark:bg-background"
                style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}
            >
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
            <div>
                {isLoading ? (
                    <div className="flex items-center justify-center h-[calc(100vh-73px)]">
                        <div className="text-center">
                            <div className="animate-spin rounded-full h-8 w-8 border-b-2 border-primary mx-auto mb-4"></div>
                            <p className="text-muted-foreground">{t('common.loading')}</p>
                        </div>
                    </div>
                ) : error ? (
                    <div className="flex items-center justify-center h-[calc(100vh-73px)]">
                        <div className="text-center text-destructive">
                            <p>{error}</p>
                        </div>
                    </div>
                ) : images.length === 0 ? (
                    <div className="flex items-center justify-center h-[calc(100vh-73px)]">
                        <div className="text-center text-muted-foreground">
                            <ImageIcon className="w-12 h-12 mx-auto mb-4 opacity-50" />
                            <p>{t('gallery.empty')}</p>
                        </div>
                    </div>
                ) : (
                    <>
                        <MasonryGrid images={images} baseURL={baseURL} onImageClick={handleImageClick} onLoadMore={loadMore} hasMore={hasMore} />
                        {/* Loading indicator */}
                        {isLoadingMore && (
                            <div className="flex items-center justify-center py-6">
                                <div className="flex items-center gap-2 text-muted-foreground">
                                    <Loader2 className="w-5 h-5 animate-spin" />
                                    <span className="text-sm">{t('common.loading')}</span>
                                </div>
                            </div>
                        )}
                    </>
                )}
            </div>
        </div>
    );
}
