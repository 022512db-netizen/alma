import { useEffect, useMemo, useRef, useState } from 'react';
import { ChevronLeft, Search } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { useI18n } from '@/hooks';
import { workspaceApiClient, type InstalledApp } from '@/services';

/** Reads an icon URL into a PNG data URL, so the project keeps its icon even if the app is later removed. */
async function iconDataUrl(url: string): Promise<string> {
    const blob = await fetch(url).then(res => {
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        return res.blob();
    });
    return new Promise((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve(String(reader.result));
        reader.onerror = () => reject(reader.error);
        reader.readAsDataURL(blob);
    });
}

function AppCell({ app, onPick }: { app: InstalledApp; onPick: (url: string) => void }) {
    const [src, setSrc] = useState<string | null>(null);
    const [failed, setFailed] = useState(false);
    useEffect(() => {
        let alive = true;
        void workspaceApiClient.getInstalledAppIconUrl(app.path).then(url => alive && setSrc(url));
        return () => {
            alive = false;
        };
    }, [app.path]);
    if (failed) return null;
    return (
        <button
            type="button"
            title={app.name}
            disabled={!src}
            onClick={() => src && onPick(src)}
            className="flex min-w-0 flex-col items-center gap-1 rounded-lg px-1 pb-1.5 pt-2 transition-colors hover:bg-muted focus-visible:bg-muted focus-visible:outline-none"
        >
            <span className="flex h-9 w-9 items-center justify-center">
                {src && <img src={src} alt="" loading="lazy" draggable={false} onError={() => setFailed(true)} className="h-9 w-9 object-contain" />}
            </span>
            <span className="w-full truncate text-center text-[10.5px] leading-tight text-muted-foreground">{app.name}</span>
        </button>
    );
}

/** The project icon popover's second page: the apps on this computer, searchable; picking one stores its icon. */
export function AppIconPicker({ apps, onBack, onPick }: { apps: InstalledApp[] | undefined; onBack: () => void; onPick: (dataUrl: string) => void }) {
    const { t } = useI18n();
    const [query, setQuery] = useState('');
    const [picking, setPicking] = useState(false);
    const inputRef = useRef<HTMLInputElement>(null);
    useEffect(() => inputRef.current?.focus(), []);

    const filtered = useMemo(() => {
        const q = query.trim().toLowerCase();
        if (!apps) return [];
        if (!q) return apps;
        // Match the shown (possibly localized) name and the bundle's own name: 日历 and Calendar both find Calendar.app.
        return apps.filter(app => app.name.toLowerCase().includes(q) || (app.path.split(/[/\\]/).pop() ?? '').toLowerCase().includes(q));
    }, [apps, query]);

    const pick = async (url: string) => {
        if (picking) return;
        setPicking(true);
        try {
            onPick(await iconDataUrl(url));
        } catch (error) {
            // The icon could not be read; stay on the list so another app can be picked.
            console.error('Failed to read app icon:', error);
        } finally {
            setPicking(false);
        }
    };

    return (
        <div className="flex h-[400px] w-[320px] flex-col">
            <div className="flex items-center gap-1 border-b border-border/60 px-1.5 py-1.5">
                <Button size="icon-sm" variant="ghost" onClick={onBack} title={t('projectCard.backToEmoji')} aria-label={t('projectCard.backToEmoji')}>
                    <ChevronLeft size={15} />
                </Button>
                <div className="relative min-w-0 flex-1">
                    <Search size={13} className="pointer-events-none absolute left-2 top-1/2 -translate-y-1/2 text-muted-foreground/70" />
                    <input
                        ref={inputRef}
                        value={query}
                        onChange={e => setQuery(e.target.value)}
                        placeholder={t('projectCard.searchApps')}
                        className="h-7 w-full rounded-md bg-foreground/[0.04] pl-7 pr-2 text-[13px] outline-none placeholder:text-muted-foreground/70 focus:bg-foreground/[0.06]"
                    />
                </div>
            </div>
            <div className="min-h-0 flex-1 overflow-y-auto p-1.5">
                {!apps ? (
                    <div className="flex h-full items-center justify-center text-xs text-muted-foreground">{t('projectCard.loadingApps')}</div>
                ) : filtered.length === 0 ? (
                    <div className="flex h-full items-center justify-center text-xs text-muted-foreground">{t('projectCard.noApps')}</div>
                ) : (
                    <div className="grid grid-cols-4 gap-0.5">
                        {filtered.map(app => (
                            <AppCell key={app.path} app={app} onPick={url => void pick(url)} />
                        ))}
                    </div>
                )}
            </div>
        </div>
    );
}
