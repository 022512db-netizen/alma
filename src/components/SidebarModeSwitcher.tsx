import { FolderKanban, LayoutGrid, List } from 'lucide-react';
import { cn } from '@/lib/utils';
import { useI18n, useSettings } from '@/hooks';
import type { AppSettings } from '@/types';

type SidebarMode = AppSettings['ui']['sidebarMode'];

interface ModeOption {
    value: SidebarMode;
    labelKey: string;
    descKey: string;
    Icon: typeof List;
}

const MODES: ModeOption[] = [
    { value: 'simple', labelKey: 'settings.ui.sidebarSimple', descKey: 'settings.ui.sidebarSimpleDesc', Icon: List },
    { value: 'project', labelKey: 'settings.ui.sidebarProject', descKey: 'settings.ui.sidebarProjectDesc', Icon: FolderKanban },
    { value: 'gtd', labelKey: 'settings.ui.sidebarGtd', descKey: 'settings.ui.sidebarGtdDesc', Icon: LayoutGrid },
];

export function SidebarModeSwitcher() {
    const { t } = useI18n();
    const { settings, updateSettings } = useSettings();
    const current: SidebarMode = settings?.ui?.sidebarMode ?? 'simple';

    const handleChange = (mode: SidebarMode) => {
        if (!settings || mode === current) return;
        updateSettings({
            ui: {
                ...settings.ui,
                sidebarMode: mode,
            },
        }).catch(console.error);
    };

    return (
        <div className="px-1 pt-0.5 pb-1">
            <div className="text-[10px] font-medium tracking-[0.08em] uppercase text-muted-foreground/70 px-1 pb-1">{t('settings.ui.sidebarMode')}</div>
            <div
                role="radiogroup"
                aria-label={t('settings.ui.sidebarMode')}
                className="sidebar-mode-switch flex items-center gap-0.5 p-0.5 bg-muted/60 dark:bg-white/[0.04] rounded-md"
            >
                {MODES.map(({ value, labelKey, descKey, Icon }) => {
                    const isActive = current === value;
                    const label = t(labelKey);
                    const desc = t(descKey);
                    return (
                        <button
                            key={value}
                            type="button"
                            role="radio"
                            aria-checked={isActive}
                            title={`${label} — ${desc}`}
                            onClick={() => handleChange(value)}
                            className={cn(
                                'flex-1 min-w-0 flex items-center justify-center gap-1 py-1 px-1.5 rounded-[4px] text-[11px] font-medium',
                                'transition-all duration-200 ease-out',
                                'focus:outline-none focus-visible:ring-1 focus-visible:ring-primary/50',
                                isActive
                                    ? 'bg-background text-foreground shadow-sm ring-1 ring-black/[0.04] dark:ring-white/[0.06]'
                                    : 'text-muted-foreground hover:text-foreground'
                            )}
                        >
                            <Icon size={12} className="shrink-0" />
                            <span className="truncate">{label}</span>
                        </button>
                    );
                })}
            </div>
        </div>
    );
}
