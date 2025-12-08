import { useState, useEffect } from 'react';
import { useI18n } from '@/hooks';
import { PromptAppRunnerContent } from '@/components/prompt-apps/PromptAppRunnerContent';
import { TwemojiIcon } from '@/components/TwemojiIcon';
import type { PromptApp } from '@/types/prompt-app';
import { X } from 'lucide-react';
import { Button } from '@/components/ui/button';

export function PromptAppRunnerWindow() {
    const { t } = useI18n();
    const [promptApp, setPromptApp] = useState<PromptApp | null>(null);
    const [isLoading, setIsLoading] = useState(true);
    const [error, setError] = useState<string | null>(null);
    const [isMac, setIsMac] = useState(false);

    useEffect(() => {
        const initialize = async () => {
            // Check platform
            if (window.platform?.get) {
                const platform = await window.platform.get();
                setIsMac(platform === 'darwin');
            }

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
        <div className="flex h-screen flex-col bg-background">
            {/* Custom title bar */}
            <div
                className="flex h-12 items-center justify-between border-b pr-4 shrink-0"
                style={
                    {
                        WebkitAppRegion: 'drag',
                        paddingLeft: isMac ? 80 : 16,
                    } as React.CSSProperties
                }
            >
                <div className="flex items-center gap-3" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    <TwemojiIcon emoji={promptApp.icon || '📝'} className="text-2xl" />
                    <h1 className="text-lg font-semibold">{promptApp.name}</h1>
                </div>
                <Button variant="ghost" size="icon" onClick={handleClose} className="h-8 w-8" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    <X size={18} />
                </Button>
            </div>

            {/* Content */}
            <div className="flex-1 overflow-hidden">
                <PromptAppRunnerContent promptApp={promptApp} onClose={handleClose} />
            </div>
        </div>
    );
}
