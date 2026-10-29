// Marking up an image for the agent: draw numbered regions, say what each one
// is about, and the marked image plus those words go into the composer. A
// port of the iOS client's lightbox annotate mode for agent chats.

import { useEffect, useRef, useState } from 'react';
import { ArrowUpRight, Circle, Loader2, MousePointer2, Pencil, Redo2, Square, Trash2, Undo2 } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { ImageAnnotator, type AnnotationTool, type ImageAnnotatorHandle, type RegionInfo } from '@/components/ImageAnnotator';
import { useI18n } from '@/hooks/useI18n';
import { cn } from '@/lib/utils';
import { annotationDraft } from '@/lib/herdr/annotate';

const COLORS = ['#ef4444', '#f59e0b', '#84cc16', '#06b6d4', '#d946ef', '#ffffff'];
const TOOLS: { tool: AnnotationTool; Icon: typeof Pencil }[] = [
    { tool: 'select', Icon: MousePointer2 },
    { tool: 'rect', Icon: Square },
    { tool: 'ellipse', Icon: Circle },
    { tool: 'brush', Icon: Pencil },
    { tool: 'arrow', Icon: ArrowUpRight },
];

export interface Annotated {
    image: Blob;
    draft: string;
}

export function AnnotateDialog({ src, onClose, onDone }: { src: string | null; onClose: () => void; onDone: (result: Annotated) => void }) {
    const { t } = useI18n();
    const annotator = useRef<ImageAnnotatorHandle>(null);
    // The canvas reads the picture's pixels, so it gets a local copy: a
    // remote one served without CORS headers would taint it.
    const [local, setLocal] = useState<string | null>(null);
    const [failed, setFailed] = useState(false);
    const [tool, setTool] = useState<AnnotationTool>('rect');
    const [color, setColor] = useState(COLORS[0]);
    const [note, setNote] = useState('');
    const [state, setState] = useState<{ canUndo: boolean; canRedo: boolean; regions: RegionInfo[] }>({ canUndo: false, canRedo: false, regions: [] });
    const [busy, setBusy] = useState(false);

    useEffect(() => {
        setLocal(null);
        setFailed(false);
        setNote('');
        setState({ canUndo: false, canRedo: false, regions: [] });
        if (!src) return;
        if (src.startsWith('blob:') || src.startsWith('data:')) {
            setLocal(src);
            return;
        }
        let url: string | null = null;
        let cancelled = false;
        void fetch(src)
            .then(r => (r.ok ? r.blob() : Promise.reject(new Error(String(r.status)))))
            .then(blob => {
                if (cancelled) return;
                url = URL.createObjectURL(blob);
                setLocal(url);
            })
            .catch(() => !cancelled && setFailed(true));
        return () => {
            cancelled = true;
            if (url) URL.revokeObjectURL(url);
        };
    }, [src]);

    const canApply = !busy && !!local && (state.regions.length > 0 || !!note.trim());

    const apply = async () => {
        if (!canApply) return;
        const flat = annotator.current?.flatten();
        if (!flat) return;
        setBusy(true);
        try {
            const image = await (await fetch(flat)).blob();
            onDone({ image, draft: annotationDraft(t('herdr.annotate.header'), state.regions, note) });
        } finally {
            setBusy(false);
        }
    };

    const iconButton =
        'flex size-8 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-muted hover:text-foreground disabled:opacity-30 disabled:hover:bg-transparent';

    return (
        <Dialog open={!!src} onOpenChange={open => !open && onClose()}>
            <DialogContent className="flex max-h-[92vh] max-w-[min(1100px,94vw)] flex-col overflow-hidden">
                <DialogHeader className="px-6">
                    <DialogTitle>{t('herdr.annotate.title')}</DialogTitle>
                </DialogHeader>
                <div className="flex min-h-0 flex-1 flex-col gap-3 px-6 pb-5">
                    <div className="flex flex-wrap items-center gap-1.5">
                        {TOOLS.map(({ tool: kind, Icon }) => (
                            <button
                                key={kind}
                                type="button"
                                onClick={() => setTool(kind)}
                                title={t(`chat.imageAnnotate.tool.${kind}`)}
                                aria-pressed={tool === kind}
                                className={cn(iconButton, tool === kind && 'bg-foreground text-background hover:bg-foreground hover:text-background')}
                            >
                                <Icon className="size-4" />
                            </button>
                        ))}
                        <div className="mx-1 h-5 w-px bg-border" />
                        {COLORS.map(c => (
                            <button
                                key={c}
                                type="button"
                                onClick={() => setColor(c)}
                                title={t('chat.imageAnnotate.color')}
                                aria-pressed={color === c}
                                className={cn(
                                    'size-6 rounded-full border-2 transition-transform',
                                    color === c ? 'scale-110 border-foreground' : 'border-border hover:scale-105'
                                )}
                                style={{ backgroundColor: c }}
                            />
                        ))}
                        <div className="mx-1 h-5 w-px bg-border" />
                        <button
                            type="button"
                            className={iconButton}
                            disabled={!state.canUndo}
                            onClick={() => annotator.current?.undo()}
                            title={t('chat.imageAnnotate.undo')}
                        >
                            <Undo2 className="size-4" />
                        </button>
                        <button
                            type="button"
                            className={iconButton}
                            disabled={!state.canRedo}
                            onClick={() => annotator.current?.redo()}
                            title={t('chat.imageAnnotate.redo')}
                        >
                            <Redo2 className="size-4" />
                        </button>
                        <button
                            type="button"
                            className={iconButton}
                            disabled={state.regions.length === 0}
                            onClick={() => annotator.current?.clear()}
                            title={t('chat.imageAnnotate.clearAll')}
                        >
                            <Trash2 className="size-4" />
                        </button>
                    </div>
                    <div className="relative flex min-h-[240px] flex-1 items-center justify-center overflow-hidden rounded-lg bg-black/85 p-3">
                        {local ? (
                            <ImageAnnotator
                                ref={annotator}
                                imageUrl={local}
                                tool={tool}
                                color={color}
                                onChange={setState}
                                className="max-h-[62vh] max-w-full"
                                regionPlaceholder={t('herdr.annotate.regionPlaceholder')}
                                removeRegionLabel={t('chat.imageAnnotate.removeRegion')}
                            />
                        ) : failed ? (
                            <span className="text-[13px] text-white/60">{t('herdr.annotate.loadFailed')}</span>
                        ) : (
                            <Loader2 className="size-5 animate-spin text-white/60" />
                        )}
                        {local && state.regions.length === 0 && (
                            <div className="pointer-events-none absolute bottom-3 left-1/2 -translate-x-1/2 rounded-full bg-black/55 px-3.5 py-1.5 text-xs text-white/70 backdrop-blur-sm">
                                {t('herdr.annotate.hint')}
                            </div>
                        )}
                    </div>
                    <div className="flex items-center gap-3">
                        <input
                            value={note}
                            onChange={e => setNote(e.target.value)}
                            onKeyDown={e => {
                                if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                                    e.preventDefault();
                                    void apply();
                                }
                            }}
                            placeholder={t('herdr.annotate.notePlaceholder')}
                            className="h-9 min-w-0 flex-1 rounded-lg border border-border bg-transparent px-3 text-left text-[13px] outline-none placeholder:text-muted-foreground/60 focus:border-foreground/30"
                        />
                        <Button type="button" variant="ghost" onClick={onClose}>
                            {t('common.cancel')}
                        </Button>
                        <Button type="button" disabled={!canApply} onClick={() => void apply()}>
                            {busy && <Loader2 className="size-4 animate-spin" />}
                            {t('herdr.annotate.add')}
                        </Button>
                    </div>
                </div>
            </DialogContent>
        </Dialog>
    );
}
