import { useState, useCallback } from 'react';
import { Button } from '@/components/ui/button';
import { TwemojiIcon } from '@/components/TwemojiIcon';
import { useI18n } from '@/hooks';
import { usePromptApps } from '@/hooks/usePromptApps';
import { Settings2 } from 'lucide-react';
import type { PromptApp } from '@/types/prompt-app';
import { PromptAppsManager } from './PromptAppsManager';
import { PromptAppRunner } from './PromptAppRunner';

interface PromptAppsMenuItemsProps {
    onOpenManager: () => void;
    onRunApp: (app: PromptApp) => void;
}

export function PromptAppsMenuItems({ onOpenManager, onRunApp }: PromptAppsMenuItemsProps) {
    const { t } = useI18n();
    const { enabledPromptApps, isLoading } = usePromptApps();

    if (isLoading) {
        return null;
    }

    return (
        <>
            {/* Prompt Apps Section */}
            {enabledPromptApps.length > 0 && (
                <div className="space-y-1">
                    <div className="text-xs font-medium text-muted-foreground px-2 py-1">{t('promptApps.title') || 'Prompt Apps'}</div>
                    {enabledPromptApps.map(app => (
                        <Button key={app.id} variant="ghost" size="sm" className="w-full justify-start gap-2 px-2" onClick={() => onRunApp(app)}>
                            <TwemojiIcon emoji={app.icon || '📝'} className="text-base" />
                            <span className="text-sm truncate">{app.name}</span>
                        </Button>
                    ))}
                </div>
            )}

            {/* Manage Button */}
            <Button variant="ghost" size="sm" className="w-full justify-start gap-2 px-2" onClick={onOpenManager}>
                <Settings2 size={14} />
                <span className="text-sm">{t('promptApps.manage') || 'Manage Prompt Apps'}</span>
            </Button>
        </>
    );
}

interface PromptAppsMenuProps {
    onItemClick?: () => void;
}

export function PromptAppsMenu({ onItemClick }: PromptAppsMenuProps) {
    const [isManagerOpen, setIsManagerOpen] = useState(false);
    const [runningApp, setRunningApp] = useState<PromptApp | null>(null);

    const handleRunApp = useCallback(
        (app: PromptApp) => {
            setRunningApp(app);
            onItemClick?.();
        },
        [onItemClick]
    );

    const handleOpenManager = useCallback(() => {
        setIsManagerOpen(true);
        onItemClick?.();
    }, [onItemClick]);

    const handleRunnerClose = useCallback(() => {
        setRunningApp(null);
    }, []);

    return (
        <>
            <PromptAppsMenuItems onOpenManager={handleOpenManager} onRunApp={handleRunApp} />

            {/* Manager Dialog - rendered outside popover context */}
            <PromptAppsManager open={isManagerOpen} onOpenChange={setIsManagerOpen} />

            {/* Runner Dialog - rendered outside popover context */}
            {runningApp && <PromptAppRunner open={!!runningApp} onOpenChange={handleRunnerClose} promptApp={runningApp} />}
        </>
    );
}
