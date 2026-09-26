import { useEffect, useRef, useState } from 'react';
import EmojiPicker, { EmojiStyle, Theme } from 'emoji-picker-react';
import useSWR from 'swr';
import { AppWindow, Globe, Pencil } from 'lucide-react';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { useI18n } from '@/hooks';
import { workspaceApiClient, type Workspace } from '@/services';
import { projectGlyph } from '@/lib/workspaceDisplay';
import { cn } from '@/lib/utils';
import { AppIconPicker } from './AppIconPicker';
import { SiteIconPicker } from './SiteIconPicker';

/**
 * The project card's title row: the icon opens an emoji picker (or, on its
 * second page, the icons of the apps on this computer), the name
 * edits in place. Only the display name changes — the folder and its path
 * stay as they are.
 */
export function ProjectIdentity({ workspace }: { workspace: Workspace }) {
    const { t } = useI18n();
    // Optimistic copies: the sidebar's list catches up via the workspace_updated broadcast.
    const [icon, setIcon] = useState(workspace.icon ?? null);
    const [name, setName] = useState(workspace.name);
    useEffect(() => setIcon(workspace.icon ?? null), [workspace.icon]);
    useEffect(() => setName(workspace.name), [workspace.name]);

    const [pickerOpen, setPickerOpen] = useState(false);
    const [pickerView, setPickerView] = useState<'emoji' | 'apps' | 'site'>('emoji');
    // Fetched while the picker is open, so the apps page opens already filled and the entry only shows where supported.
    const { data: installed } = useSWR(pickerOpen ? ['installed-apps'] : null, () => workspaceApiClient.getInstalledApps(), {
        revalidateOnFocus: false,
        dedupingInterval: 60_000,
    });
    const [editing, setEditing] = useState(false);
    const [draft, setDraft] = useState('');
    const inputRef = useRef<HTMLInputElement>(null);
    // Enter/Esc end the edit themselves; the blur from the input unmounting must not act again.
    const settledRef = useRef(false);

    const glyph = projectGlyph({ ...workspace, icon, name });
    const isDark = typeof document !== 'undefined' && document.documentElement.classList.contains('dark');

    const saveIcon = async (next: string | null) => {
        setPickerOpen(false);
        const prev = icon;
        setIcon(next);
        try {
            await workspaceApiClient.updateWorkspace(workspace.id, { icon: next });
        } catch (error) {
            // Roll back the optimistic glyph; the old one is still stored.
            setIcon(prev);
            console.error('Failed to update project icon:', error);
        }
    };

    const startEdit = () => {
        setDraft(name);
        settledRef.current = false;
        setEditing(true);
        requestAnimationFrame(() => inputRef.current?.select());
    };

    const commitName = async () => {
        if (settledRef.current) return;
        settledRef.current = true;
        setEditing(false);
        const next = draft.trim();
        if (!next || next === name) return;
        const prev = name;
        setName(next);
        try {
            await workspaceApiClient.updateWorkspace(workspace.id, { name: next });
        } catch (error) {
            // Roll back the optimistic name; the old one is still stored.
            setName(prev);
            console.error('Failed to rename project:', error);
        }
    };

    return (
        <div className="flex min-w-0 items-center gap-2.5">
            <Popover
                open={pickerOpen}
                onOpenChange={open => {
                    setPickerOpen(open);
                    if (open) setPickerView('emoji');
                }}
            >
                <PopoverTrigger asChild>
                    <button
                        type="button"
                        title={t('projectCard.changeIcon')}
                        className={cn(
                            'flex h-7 w-7 shrink-0 items-center justify-center rounded-[8px] transition-colors',
                            // An app icon carries its own shape, so it goes without the tile.
                            glyph.image ? 'hover:opacity-80' : 'border border-foreground/[0.08] bg-foreground/[0.04] hover:bg-foreground/[0.08]',
                            glyph.isEmoji ? 'text-[15px] leading-none' : 'text-[12px] font-semibold text-muted-foreground/80'
                        )}
                    >
                        {glyph.image ? <img src={glyph.image} alt="" draggable={false} className="h-7 w-7 object-contain" /> : glyph.text}
                    </button>
                </PopoverTrigger>
                <PopoverContent className="w-auto overflow-hidden p-0" align="start" sideOffset={6}>
                    {pickerView === 'apps' ? (
                        <AppIconPicker apps={installed?.apps} onBack={() => setPickerView('emoji')} onPick={dataUrl => void saveIcon(dataUrl)} />
                    ) : pickerView === 'site' ? (
                        <SiteIconPicker onBack={() => setPickerView('emoji')} onPick={dataUrl => void saveIcon(dataUrl)} />
                    ) : (
                        <>
                            <EmojiPicker
                                emojiStyle={EmojiStyle.NATIVE}
                                theme={isDark ? Theme.DARK : Theme.LIGHT}
                                onEmojiClick={emoji => void saveIcon(emoji.emoji)}
                                width={320}
                                height={360}
                                lazyLoadEmojis
                                skinTonesDisabled
                                previewConfig={{ showPreview: false }}
                                searchPlaceHolder={t('projectCard.searchEmoji')}
                                // The popover already draws the frame, so the picker's border goes invisible (not
                                // removed: its column count is measured with that border in place).
                                style={{
                                    borderColor: 'transparent',
                                    borderRadius: 0,
                                    ['--epr-bg-color' as string]: 'var(--popover)',
                                    ['--epr-category-label-bg-color' as string]: 'var(--popover)',
                                }}
                            />
                            <div className="flex flex-col border-t border-border/60 px-2 py-1.5">
                                {installed?.supported && (
                                    <button
                                        type="button"
                                        onClick={() => setPickerView('apps')}
                                        className="flex w-full items-center gap-2 rounded-md px-2 py-1 text-left text-xs text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                                    >
                                        <AppWindow size={13} className="shrink-0" />
                                        <span className="flex-1 truncate text-left">{t('projectCard.fromApp')}</span>
                                    </button>
                                )}
                                <button
                                    type="button"
                                    onClick={() => setPickerView('site')}
                                    className="flex w-full items-center gap-2 rounded-md px-2 py-1 text-left text-xs text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                                >
                                    <Globe size={13} className="shrink-0" />
                                    <span className="flex-1 truncate text-left">{t('projectCard.fromWebsite')}</span>
                                </button>
                                {icon && (
                                    <button
                                        type="button"
                                        onClick={() => void saveIcon(null)}
                                        className="w-full rounded-md px-2 py-1 text-left text-xs text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                                    >
                                        {t('projectCard.useLetterIcon')}
                                    </button>
                                )}
                            </div>
                        </>
                    )}
                </PopoverContent>
            </Popover>
            {editing ? (
                <input
                    ref={inputRef}
                    value={draft}
                    onChange={e => setDraft(e.target.value)}
                    onBlur={() => void commitName()}
                    onKeyDown={e => {
                        if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                            e.preventDefault();
                            void commitName();
                        } else if (e.key === 'Escape') {
                            // Esc cancels the rename without closing the dialog.
                            e.preventDefault();
                            e.stopPropagation();
                            settledRef.current = true;
                            setEditing(false);
                        }
                    }}
                    aria-label={t('projectCard.rename')}
                    className="min-w-0 flex-1 rounded-md border border-input bg-transparent px-1.5 py-0.5 -my-0.5 -ml-[7px] text-base font-medium leading-none tracking-tight text-gray-700 outline-none dark:text-gray-200 focus:border-ring"
                />
            ) : (
                <button type="button" onClick={startEdit} title={t('projectCard.rename')} className="group/name flex min-w-0 items-center gap-1.5 text-left">
                    <span className="truncate text-base font-medium leading-snug tracking-tight text-gray-700 dark:text-gray-200">{name}</span>
                    <Pencil size={12} className="shrink-0 text-muted-foreground/0 transition-colors group-hover/name:text-muted-foreground/70" />
                </button>
            )}
        </div>
    );
}
