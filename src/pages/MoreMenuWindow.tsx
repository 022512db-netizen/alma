import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { Cog, ImageIcon, MessageSquare, Music } from 'lucide-react';
import { useI18n } from '@/hooks';
import { SidebarModeSwitcher } from '@/components/SidebarModeSwitcher';
import { PromptAppsMenuItems } from '@/components/prompt-apps/PromptAppsMenu';

const SHADOW_PAD_TOP = 16;
const SHADOW_PAD_X = 16;
const SHADOW_PAD_BOTTOM = 13;
const BUBBLE_BOX_SHADOW = '0 3px 10px rgba(0, 0, 0, 0.32), 0 1px 3px rgba(0, 0, 0, 0.2)';
const ARROW_HEIGHT = 8;
const ARROW_WIDTH = 16;

interface AnchorPayload {
    arrowOffsetX: number;
    showExternalThreads: boolean;
}

export function MoreMenuWindow() {
    const { t } = useI18n();
    const bubbleRef = useRef<HTMLDivElement>(null);
    const [arrowOffsetX, setArrowOffsetX] = useState(120);
    const [showExternalThreads, setShowExternalThreads] = useState(false);
    const [isSettingsClicked, setIsSettingsClicked] = useState(false);
    const [visible, setVisible] = useState(false);

    useEffect(() => {
        const off = window.moreMenu.onSetAnchor((data: AnchorPayload) => {
            setArrowOffsetX(data.arrowOffsetX);
            setShowExternalThreads(!!data.showExternalThreads);
            setVisible(true);
        });
        const offHide = window.moreMenu.onHide(() => setVisible(false));
        return () => {
            off();
            offHide();
        };
    }, []);

    useEffect(() => {
        const onBlur = () => window.moreMenu.close();
        const onKey = (e: KeyboardEvent) => {
            if (e.key === 'Escape') window.moreMenu.close();
        };
        window.addEventListener('blur', onBlur);
        window.addEventListener('keydown', onKey);
        return () => {
            window.removeEventListener('blur', onBlur);
            window.removeEventListener('keydown', onKey);
        };
    }, []);

    useLayoutEffect(() => {
        const el = bubbleRef.current;
        if (!el) return;
        const report = () => {
            const r = el.getBoundingClientRect();
            const w = Math.ceil(r.width) + SHADOW_PAD_X * 2;
            const h = Math.ceil(r.height) + SHADOW_PAD_TOP + SHADOW_PAD_BOTTOM;
            window.moreMenu.reportSize(w, h);
        };
        report();
        const ro = new ResizeObserver(report);
        ro.observe(el);
        return () => ro.disconnect();
    }, []);

    const close = () => window.moreMenu.close();

    return (
        <div className="h-screen w-screen bg-transparent select-none overflow-hidden" style={{ pointerEvents: 'none' }}>
            <div
                className={cn(
                    'absolute left-1/2 -translate-x-1/2 transition-all duration-150 ease-out',
                    visible ? 'opacity-100 translate-y-0' : 'opacity-0 -translate-y-1'
                )}
                style={{ top: SHADOW_PAD_TOP, pointerEvents: 'auto' }}
                onMouseEnter={() => window.moreMenu.cancelClose()}
                onMouseLeave={() => window.moreMenu.scheduleClose()}
            >
                <div
                    ref={bubbleRef}
                    className="relative bg-popover text-popover-foreground border border-border/60 rounded-lg p-1 flex flex-col gap-1"
                    style={{ minWidth: 200, maxWidth: 260, boxShadow: BUBBLE_BOX_SHADOW }}
                >
                    <SidebarModeSwitcher />
                    <div className="h-px bg-border my-1" />
                    <PromptAppsMenuItems
                        appsListMaxHeight={240}
                        onOpenManager={() => {
                            window.moreMenu.emit('open-prompt-apps-manager');
                            close();
                        }}
                        onRunApp={app => {
                            if (window.promptAppRunner?.open) {
                                window.promptAppRunner.open(app);
                            }
                            close();
                        }}
                    />
                    <div className="h-px bg-border my-1" />
                    <Button
                        variant="ghost"
                        size="sm"
                        className="justify-start gap-2 px-2"
                        onClick={() => {
                            close();
                            window.galleryWindow?.open().catch(console.error);
                        }}
                    >
                        <ImageIcon size={14} />
                        <span className="text-sm">{t('gallery.title')}</span>
                    </Button>
                    <Button
                        variant="ghost"
                        size="sm"
                        className="justify-start gap-2 px-2"
                        onClick={() => {
                            close();
                            window.liveCodingWindow?.open().catch(console.error);
                        }}
                    >
                        <Music size={14} />
                        <span className="text-sm">{t('liveCoding.title')}</span>
                    </Button>
                    <Button
                        variant="ghost"
                        size="sm"
                        className="justify-start gap-2 px-2"
                        onClick={() => {
                            setIsSettingsClicked(true);
                            setTimeout(() => setIsSettingsClicked(false), 300);
                            close();
                            window.settingsWindow?.open().catch(console.error);
                        }}
                    >
                        <Cog size={14} className={cn('transition-transform duration-300 ease-out', isSettingsClicked && 'rotate-90')} />
                        <span className="text-sm">{t('settings.title')}</span>
                    </Button>
                    <div className="h-px bg-border my-1" />
                    <Button
                        variant="ghost"
                        size="sm"
                        className="justify-start gap-2 px-2"
                        onClick={() => {
                            const next = !showExternalThreads;
                            setShowExternalThreads(next);
                            window.moreMenu.emit('toggle-external-threads', next);
                            close();
                        }}
                    >
                        <MessageSquare size={14} />
                        <span className="text-sm">{showExternalThreads ? 'Hide' : 'Show'} External Chats</span>
                    </Button>

                    <svg
                        aria-hidden
                        width={ARROW_WIDTH}
                        height={ARROW_HEIGHT}
                        viewBox={`0 0 ${ARROW_WIDTH} ${ARROW_HEIGHT}`}
                        className="absolute"
                        style={{
                            left: Math.max(8, arrowOffsetX - SHADOW_PAD_X - ARROW_WIDTH / 2),
                            bottom: -ARROW_HEIGHT + 1,
                            filter: 'drop-shadow(0 1px 0 var(--border))',
                        }}
                    >
                        <path d={`M0 0 L${ARROW_WIDTH / 2} ${ARROW_HEIGHT} L${ARROW_WIDTH} 0 Z`} fill="var(--popover)" />
                    </svg>
                </div>
            </div>
        </div>
    );
}
