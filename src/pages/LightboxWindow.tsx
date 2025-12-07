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

// Fetch image metadata by id
async function fetchImageMetadata(baseURL: string, imageId: string): Promise<GalleryImage | null> {
    try {
        const response = await fetch(`${baseURL}/api/gallery/images`);
        if (!response.ok) return null;
        const images: GalleryImage[] = await response.json();
        return images.find(img => img.id === imageId) || null;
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

// Optimized image component
const OptimizedImage = ({
    src,
    alt,
    className,
    onClick,
}: {
    src: string;
    alt: string;
    className?: string;
    onClick?: (event: React.MouseEvent<HTMLImageElement>) => void;
}) => {
    const [blobUrl, setBlobUrl] = useState<string | null>(null);
    const blobUrlRef = useRef<string | null>(null);
    const isDataUrl = src.startsWith('data:');

    useEffect(() => {
        if (!isDataUrl) return;

        let cancelled = false;

        const blob = dataUrlToBlob(src);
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
    }, [src, isDataUrl]);

    useEffect(() => {
        return () => {
            if (blobUrlRef.current) {
                URL.revokeObjectURL(blobUrlRef.current);
                blobUrlRef.current = null;
            }
        };
    }, [src]);

    const displaySrc = blobUrl || src;

    return <img src={displaySrc} alt={alt} className={className} onClick={onClick} />;
};

export function LightboxWindow() {
    const { t } = useI18n();
    const [imageIds, setImageIds] = useState<string[]>([]);
    const [currentIndex, setCurrentIndex] = useState(0);
    const [imageUrl, setImageUrl] = useState<string | null>(null);
    const [imageMetadata, setImageMetadata] = useState<GalleryImage | null>(null);
    const [isLoading, setIsLoading] = useState(true);
    const [copySuccess, setCopySuccess] = useState(false);
    const [baseURL, setBaseURL] = useState<string>('');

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

    // Fetch current image URL and metadata when index changes
    useEffect(() => {
        if (!baseURL || imageIds.length === 0) return;

        const currentImageId = imageIds[currentIndex];
        if (!currentImageId) return;

        setIsLoading(true);
        setImageUrl(null);

        Promise.all([fetchImageUrl(baseURL, currentImageId), fetchImageMetadata(baseURL, currentImageId)]).then(([url, metadata]) => {
            setImageUrl(url);
            setImageMetadata(metadata);
            setIsLoading(false);
        });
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
            <div className="flex-1 flex items-center justify-center p-4 relative">
                {/* Previous button */}
                {imageIds.length > 1 && (
                    <Button
                        size="icon"
                        variant="ghost"
                        className="absolute left-4 text-white/70 hover:text-white hover:bg-white/10 w-12 h-12"
                        onClick={handlePrev}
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
                    <OptimizedImage src={imageUrl} alt={imageMetadata?.filename || 'Image'} className="max-w-full max-h-full object-contain rounded-lg" />
                )}

                {/* Next button */}
                {imageIds.length > 1 && (
                    <Button
                        size="icon"
                        variant="ghost"
                        className="absolute right-4 text-white/70 hover:text-white hover:bg-white/10 w-12 h-12"
                        onClick={handleNext}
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
