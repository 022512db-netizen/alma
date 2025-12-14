import { useState, useEffect, useRef, useCallback } from 'react';
import { useI18n } from '@/hooks';
import { PromptAppRunnerContent } from '@/components/prompt-apps/PromptAppRunnerContent';
import { TwemojiIcon } from '@/components/TwemojiIcon';
import type { PromptApp } from '@/types/prompt-app';
import { X } from 'lucide-react';
import { Button } from '@/components/ui/button';

// Get twemoji SVG URL for an emoji
function getTwemojiUrl(emoji: string): string {
    const codePoints = [...emoji]
        .map(char => char.codePointAt(0)?.toString(16))
        .filter(Boolean)
        .join('-');
    return `https://cdn.jsdelivr.net/gh/twitter/twemoji@latest/assets/svg/${codePoints}.svg`;
}

// Set favicon dynamically
function setFavicon(url: string) {
    let link = document.querySelector<HTMLLinkElement>("link[rel*='icon']");
    if (!link) {
        link = document.createElement('link');
        link.rel = 'icon';
        document.head.appendChild(link);
    }
    link.href = url;
}

export function PromptAppRunnerWindow() {
    const { t } = useI18n();
    const [promptApp, setPromptApp] = useState<PromptApp | null>(null);
    const [isLoading, setIsLoading] = useState(true);
    const [error, setError] = useState<string | null>(null);

    useEffect(() => {
        const initialize = async () => {
            // Fetch prompt app
            try {
                if (window.promptAppRunner?.getPromptApp) {
                    const app = await window.promptAppRunner.getPromptApp();
                    if (app && typeof app === 'object' && 'id' in app) {
                        setPromptApp(app as PromptApp);
                    } else {
                        setError('Prompt app not found');
                    }
                } else {
                    setError('IPC not available');
                }
            } catch (err) {
                console.error('Failed to fetch prompt app:', err);
                setError('Failed to load prompt app');
            } finally {
                setIsLoading(false);
            }
        };

        initialize();
    }, []);

    // Update document title and favicon when promptApp is loaded
    useEffect(() => {
        if (promptApp) {
            const emoji = promptApp.icon || '📝';
            document.title = `${emoji} ${promptApp.name} - Alma`;
            setFavicon(getTwemojiUrl(emoji));
        }
    }, [promptApp]);

    // Debounced window resize handler to save window size
    const resizeTimeoutRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const saveWindowSize = useCallback(
        (width: number, height: number) => {
            if (promptApp && window.promptAppRunner?.saveWindowSize) {
                window.promptAppRunner.saveWindowSize(promptApp.id, width, height);
            }
        },
        [promptApp]
    );

    useEffect(() => {
        const handleResize = () => {
            if (resizeTimeoutRef.current) {
                clearTimeout(resizeTimeoutRef.current);
            }
            resizeTimeoutRef.current = setTimeout(() => {
                saveWindowSize(window.innerWidth, window.innerHeight);
            }, 500);
        };

        window.addEventListener('resize', handleResize);
        return () => {
            window.removeEventListener('resize', handleResize);
            if (resizeTimeoutRef.current) {
                clearTimeout(resizeTimeoutRef.current);
            }
        };
    }, [saveWindowSize]);

    const handleClose = () => {
        if (window.promptAppRunner?.close) {
            window.promptAppRunner.close();
        }
    };

    if (isLoading) {
        return (
            <div className="flex h-screen items-center justify-center bg-background">
                <div className="flex items-center gap-2 text-muted-foreground">
                    <div className="w-2 h-2 rounded-full bg-primary animate-bounce [animation-delay:-0.3s]" />
                    <div className="w-2 h-2 rounded-full bg-primary animate-bounce [animation-delay:-0.15s]" />
                    <div className="w-2 h-2 rounded-full bg-primary animate-bounce" />
                    <span className="ml-2">{t('common.loading') || 'Loading...'}</span>
                </div>
            </div>
        );
    }

    if (error || !promptApp) {
        return (
            <div className="flex h-screen flex-col items-center justify-center gap-4 bg-background">
                <p className="text-destructive">{error || 'Unknown error'}</p>
                <Button variant="outline" onClick={handleClose}>
                    {t('common.close') || 'Close'}
                </Button>
            </div>
        );
    }

    return (
        <div className="flex h-screen flex-col bg-slate-100 dark:bg-background">
            {/* Custom title bar */}
            <div className="flex h-12 items-center justify-between px-4 shrink-0" style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}>
                <div className="flex items-center gap-2.5 select-none">
                    <TwemojiIcon emoji={promptApp.icon || '📝'} className="text-lg" />
                    <h1 className="text-sm font-medium tracking-tight text-foreground/80">{promptApp.name}</h1>
                    <span className="text-xs text-muted-foreground/60 font-light">Alma</span>
                </div>
                <Button
                    variant="ghost"
                    size="icon"
                    onClick={handleClose}
                    className="h-7 w-7 text-muted-foreground/60 hover:text-foreground"
                    style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                >
                    <X size={14} />
                </Button>
            </div>

            {/* Content */}
            <div className="flex-1 overflow-hidden" style={promptApp.fontSize ? { fontSize: `${promptApp.fontSize}px` } : undefined}>
                <PromptAppRunnerContent promptApp={promptApp} onClose={handleClose} />
            </div>
        </div>
    );
}
