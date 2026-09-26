import { useEffect, useRef, useState } from 'react';
import { ChevronLeft, Globe } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { useI18n } from '@/hooks';
import { workspaceApiClient } from '@/services';

type State = { kind: 'idle' } | { kind: 'loading' } | { kind: 'error' } | { kind: 'found'; dataUrl: string; host: string };

function hostOf(input: string): string {
    try {
        return new URL(/^[a-z][a-z0-9+.-]*:\/\//i.test(input) ? input : `https://${input}`).hostname;
    } catch {
        // The server decides what counts as a URL; show what was typed.
        return input;
    }
}

/** The project icon popover's website page: enter an address, preview the site's icon, keep it. */
export function SiteIconPicker({ onBack, onPick }: { onBack: () => void; onPick: (dataUrl: string) => void }) {
    const { t } = useI18n();
    const [url, setUrl] = useState('');
    const [state, setState] = useState<State>({ kind: 'idle' });
    const inputRef = useRef<HTMLInputElement>(null);
    const requestRef = useRef(0);
    useEffect(() => inputRef.current?.focus(), []);

    const lookup = async () => {
        const input = url.trim();
        if (!input) return;
        const request = ++requestRef.current;
        setState({ kind: 'loading' });
        try {
            const dataUrl = await workspaceApiClient.getSiteIcon(input);
            if (request === requestRef.current) setState({ kind: 'found', dataUrl, host: hostOf(input) });
        } catch (error) {
            // No readable icon (or the site is unreachable): say so and let another address be tried.
            console.error('Failed to fetch site icon:', error);
            if (request === requestRef.current) setState({ kind: 'error' });
        }
    };

    return (
        <div className="flex h-[400px] w-[320px] flex-col">
            <div className="flex items-center gap-1 border-b border-border/60 px-1.5 py-1.5">
                <Button size="icon-sm" variant="ghost" onClick={onBack} title={t('projectCard.backToEmoji')} aria-label={t('projectCard.backToEmoji')}>
                    <ChevronLeft size={15} />
                </Button>
                <div className="relative min-w-0 flex-1">
                    <Globe size={13} className="pointer-events-none absolute left-2 top-1/2 -translate-y-1/2 text-muted-foreground/70" />
                    <input
                        ref={inputRef}
                        value={url}
                        onChange={e => {
                            setUrl(e.target.value);
                            if (state.kind !== 'loading') setState({ kind: 'idle' });
                        }}
                        onKeyDown={e => {
                            if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                                e.preventDefault();
                                void lookup();
                            }
                        }}
                        placeholder={t('projectCard.siteUrlPlaceholder')}
                        spellCheck={false}
                        autoCapitalize="off"
                        autoCorrect="off"
                        className="h-7 w-full rounded-md bg-foreground/[0.04] pl-7 pr-2 text-[13px] outline-none placeholder:text-muted-foreground/70 focus:bg-foreground/[0.06]"
                    />
                </div>
            </div>
            <div className="flex min-h-0 flex-1 flex-col items-center justify-center px-6 text-center">
                {state.kind === 'found' ? (
                    <>
                        <div className="flex h-16 w-16 items-center justify-center rounded-2xl border border-foreground/[0.08] bg-foreground/[0.03]">
                            <img src={state.dataUrl} alt="" draggable={false} className="h-10 w-10 object-contain" />
                        </div>
                        <div className="mt-3 max-w-full truncate text-[13px] text-foreground">{state.host}</div>
                        <Button size="sm" className="mt-4" onClick={() => onPick(state.dataUrl)}>
                            {t('projectCard.useSiteIcon')}
                        </Button>
                    </>
                ) : (
                    <>
                        {/* Same tile as the found state, so the preview lands where the placeholder was. */}
                        <div className="flex h-16 w-16 items-center justify-center rounded-2xl border border-foreground/[0.08] bg-foreground/[0.03] text-muted-foreground/50">
                            <Globe size={24} strokeWidth={1.5} className={state.kind === 'loading' ? 'animate-pulse' : undefined} />
                        </div>
                        <p className="mt-3 text-xs leading-relaxed text-muted-foreground">
                            {state.kind === 'loading'
                                ? t('projectCard.loadingSiteIcon')
                                : state.kind === 'error'
                                  ? t('projectCard.noSiteIcon')
                                  : t('projectCard.siteHint')}
                        </p>
                    </>
                )}
            </div>
        </div>
    );
}
