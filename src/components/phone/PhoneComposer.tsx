// The phone composer. Same props as ChatComposer so Chat/Main swap it in
// without knowing, but built from the phone's vocabulary instead of the
// desktop toolbar's:
//
//   ┌──────────────────────────────────────────┐
//   │ [thumb] [thumb]                          │  attachments, only when any
//   │ Message…                                 │  17px, grows to 6 lines
//   │ (+)  ⟨logo⟩ Model ˅   ⟨brain⟩ High ˅   (↑)│  one accessory row
//   └──────────────────────────────────────────┘
//
// "+" opens an action sheet (Photo Library / Take Photo / Choose File),
// the model chip opens a bottom sheet grouped by provider, the thinking chip
// an action sheet of levels. Tools, skills, MCP, workspace, worktree,
// incognito, artifacts and the slash/@ pickers are Mac decisions: the phone
// inherits whatever the thread (or the Mac's defaults) already has.

import { useCallback, useEffect, useMemo, useRef, useState, type ChangeEvent } from 'react';
import { ArrowUp, Brain, Camera, Check, ChevronDown, FileText, Images, Plus, Search, Square, X } from 'lucide-react';
import { useI18n } from '@/hooks';
import type { ChatComposerProps } from '@/components/ChatComposer';
import type { ReasoningEffort } from '@/components/ReasoningEffortAction';
import type { PromptInputTextareaRef } from '@/components/ai-elements/prompt-input';
import { ProviderLogo } from '@/components/ui/provider-logo';
import { buildModelOptions } from '@/lib/modelUtils';
import { cn } from '@/lib/utils';
import { PhoneActionSheet, PhoneSheet, type PhoneAction } from './PhoneSheet';
import './phoneI18n';

// Mirrors ChatComposer's DEFAULT_ACCEPT (not exported there).
const FILE_ACCEPT =
    'image/*,.pdf,.doc,.docx,.txt,.md,.json,.csv,.tex,.bib,.log,.xml,.yaml,.yml,.toml,.ini,.html,.css,.js,.jsx,.ts,.tsx,.py,.rb,.go,.rs,.java,.c,.cc,.cpp,.h,.hpp,.sh,.zsh,.sql,.ipynb,.rtf';

const DEFAULT_EFFORTS: ReasoningEffort[] = ['low', 'medium', 'high', 'xhigh'];
const EFFORT_ORDER: ReasoningEffort[] = ['off', 'low', 'medium', 'high', 'xhigh', 'max', 'ultra'];
const EFFORT_LABEL: Record<ReasoningEffort, string> = {
    off: 'Off',
    low: 'Low',
    medium: 'Medium',
    high: 'High',
    xhigh: 'Extra High',
    max: 'Max',
    ultra: 'Ultra',
};

const MAX_LINES = 6;
const LINE_HEIGHT = 24;

function dataUrlToFile(dataUrl: string, name: string): File | null {
    const comma = dataUrl.indexOf(',');
    if (comma < 0) return null;
    const header = dataUrl.slice(0, comma);
    const mediaType = /^data:([^;]+)/.exec(header)?.[1] ?? 'image/jpeg';
    const isBase64 = /;base64/i.test(header);
    const body = dataUrl.slice(comma + 1);
    try {
        const bytes = isBase64 ? Uint8Array.from(atob(body), c => c.charCodeAt(0)) : new TextEncoder().encode(decodeURIComponent(body));
        return new File([bytes], name, { type: mediaType });
    } catch {
        return null;
    }
}

function readAsDataUrl(file: File): Promise<string | undefined> {
    return new Promise(resolve => {
        const reader = new FileReader();
        reader.onload = () => resolve(typeof reader.result === 'string' ? reader.result : undefined);
        reader.onerror = () => resolve(undefined);
        reader.readAsDataURL(file);
    });
}

export function PhoneComposer(props: ChatComposerProps) {
    const {
        input,
        onInputChange,
        attachments,
        onFileSelect,
        onRemoveAttachment,
        selectedModel,
        onModelChange,
        reasoningEffort,
        onReasoningEffortChange,
        models,
        onSubmit,
        isSubmitting,
        isStreaming,
        onStop,
        errorMode,
        textareaPlaceholder,
        textareaAutoFocus,
        textareaRef,
        onTextareaHeightChange,
        className,
    } = props;
    const { t } = useI18n();

    const rootRef = useRef<HTMLDivElement>(null);
    const taRef = useRef<HTMLTextAreaElement>(null);
    const imageInputRef = useRef<HTMLInputElement>(null);
    const cameraInputRef = useRef<HTMLInputElement>(null);
    const fileInputRef = useRef<HTMLInputElement>(null);

    const [attachOpen, setAttachOpen] = useState(false);
    const [modelOpen, setModelOpen] = useState(false);
    const [effortOpen, setEffortOpen] = useState(false);
    const [query, setQuery] = useState('');

    // ---- textarea: auto-grow, expose adjustToContent/resetHeight like PromptInput
    const adjust = useCallback(() => {
        const ta = taRef.current;
        if (!ta) return;
        ta.style.height = '0px';
        const max = LINE_HEIGHT * MAX_LINES;
        const next = Math.min(Math.max(ta.scrollHeight, LINE_HEIGHT), max);
        ta.style.height = `${next}px`;
        ta.style.overflowY = ta.scrollHeight > max ? 'auto' : 'hidden';
    }, []);

    useEffect(() => {
        const ta = taRef.current;
        if (!ta) return;
        const augmented = Object.assign(ta, {
            adjustToContent: adjust,
            resetHeight: () => {
                ta.style.height = `${LINE_HEIGHT}px`;
                ta.style.overflowY = 'hidden';
            },
        }) as PromptInputTextareaRef;
        if (typeof textareaRef === 'function') textareaRef(augmented);
        else if (textareaRef && 'current' in textareaRef) (textareaRef as { current: PromptInputTextareaRef | null }).current = augmented;
        return () => {
            if (typeof textareaRef === 'function') textareaRef(null);
            else if (textareaRef && 'current' in textareaRef) (textareaRef as { current: PromptInputTextareaRef | null }).current = null;
        };
    }, [adjust, textareaRef]);

    useEffect(() => {
        adjust();
    }, [input, adjust]);

    // Report the whole card's height (attachments included) — Chat.tsx uses it
    // to keep the last message clear of the composer.
    useEffect(() => {
        const el = rootRef.current;
        if (!el || !onTextareaHeightChange) return;
        const ro = new ResizeObserver(entries => {
            const h = entries[0]?.contentRect.height;
            if (typeof h === 'number') onTextareaHeightChange(h);
        });
        ro.observe(el);
        return () => ro.disconnect();
    }, [onTextareaHeightChange]);

    // ---- models
    const options = useMemo(() => buildModelOptions(models), [models]);
    const selected = useMemo(() => options.find(o => o.value === selectedModel), [options, selectedModel]);
    // ACP agents choose the effort themselves and ignore ours (see ChatComposer).
    const supportsReasoning = selected?.capabilities?.reasoning === true && selected.providerType !== 'acp';
    const efforts = useMemo<ReasoningEffort[]>(() => {
        const raw = (selected?.capabilities as { reasoningLevels?: unknown } | undefined)?.reasoningLevels;
        const list = Array.isArray(raw) ? (raw.filter(v => typeof v === 'string' && v in EFFORT_LABEL) as ReasoningEffort[]) : [];
        const base = list.length ? list : DEFAULT_EFFORTS;
        return EFFORT_ORDER.filter(e => e === 'off' || base.includes(e));
    }, [selected]);

    const grouped = useMemo(() => {
        const q = query.trim().toLowerCase();
        const groups = new Map<string, typeof options>();
        for (const o of options) {
            if (q && !`${o.label} ${o.providerName ?? ''} ${o.modelId ?? ''}`.toLowerCase().includes(q)) continue;
            const key = o.providerName ?? '';
            const arr = groups.get(key);
            if (arr) arr.push(o);
            else groups.set(key, [o]);
        }
        return Array.from(groups.entries());
    }, [options, query]);

    // ---- attachments
    const addImage = useCallback(
        async (dataUrl: string, format: string) => {
            const ext = format?.toLowerCase() || 'jpeg';
            const file = dataUrlToFile(dataUrl, `photo-${Date.now()}.${ext === 'jpg' ? 'jpeg' : ext}`);
            if (!file) return;
            onFileSelect(file, dataUrl, file.type);
        },
        [onFileSelect]
    );

    const pickFromLibrary = useCallback(async () => {
        const cam = window.almaCamera;
        if (!cam) {
            imageInputRef.current?.click();
            return;
        }
        const many = await cam.pickMany?.(6).catch(() => null);
        if (many && many.length) {
            for (const p of many) await addImage(p.dataUrl, p.format);
            return;
        }
        const one = await cam.pickImage().catch(() => null);
        if (one) await addImage(one.dataUrl, one.format);
    }, [addImage]);

    const takePhoto = useCallback(async () => {
        const cam = window.almaCamera;
        if (!cam) {
            cameraInputRef.current?.click();
            return;
        }
        const shot = await cam.takePhoto().catch(() => null);
        if (shot) await addImage(shot.dataUrl, shot.format);
    }, [addImage]);

    const onInputFiles = useCallback(
        async (e: ChangeEvent<HTMLInputElement>) => {
            const files = Array.from(e.target.files ?? []);
            e.target.value = '';
            for (const file of files) {
                if (file.type.startsWith('image/')) {
                    const dataUrl = await readAsDataUrl(file);
                    onFileSelect(file, dataUrl, file.type);
                } else {
                    onFileSelect(file, undefined, file.type || 'application/octet-stream');
                }
            }
        },
        [onFileSelect]
    );

    const attachActions: PhoneAction[] = [
        { id: 'library', label: t('phone.composer.photoLibrary', 'Photo Library'), icon: <Images size={22} />, onSelect: () => void pickFromLibrary() },
        { id: 'camera', label: t('phone.composer.takePhoto', 'Take Photo'), icon: <Camera size={22} />, onSelect: () => void takePhoto() },
        { id: 'file', label: t('phone.composer.chooseFile', 'Choose File'), icon: <FileText size={22} />, onSelect: () => fileInputRef.current?.click() },
    ];

    const effortActions: PhoneAction[] = efforts.map(e => ({
        id: e,
        label: e === 'off' ? t('phone.composer.thinkingOff', 'Off') : EFFORT_LABEL[e],
        icon: reasoningEffort === e ? <Check size={20} strokeWidth={2.5} /> : <span className="w-5" />,
        onSelect: () => {
            void window.almaHaptics?.selection();
            onReasoningEffortChange(e);
        },
    }));

    // ---- submit
    const canSend = !isSubmitting && (input.trim().length > 0 || attachments.length > 0);
    const submit = useCallback(() => {
        if (isStreaming) {
            void window.almaHaptics?.impact('light');
            onStop?.();
            return;
        }
        if (!canSend) return;
        void window.almaHaptics?.impact('light');
        onSubmit();
    }, [isStreaming, onStop, canSend, onSubmit]);

    const chip = 'flex h-9 max-w-[46vw] items-center gap-1.5 rounded-full px-3 text-[14px] font-medium text-foreground/80 active:bg-muted disabled:opacity-40';

    return (
        <div
            ref={rootRef}
            data-phone-composer=""
            className={cn(
                'relative flex w-full flex-col rounded-[22px] bg-background',
                errorMode ? 'ring-1 ring-destructive/50' : 'ring-1 ring-border/60',
                className
            )}
            style={{ boxShadow: '0 6px 24px rgba(0,0,0,0.08)' }}
        >
            {attachments.length > 0 && (
                <div className="flex gap-2 overflow-x-auto px-3 pt-3 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
                    {attachments.map((a, i) => (
                        <div key={`${a.file.name}-${i}`} className="relative h-[68px] w-[68px] shrink-0 overflow-hidden rounded-[14px] bg-muted">
                            {a.dataUrl && (a.mediaType ?? a.file.type).startsWith('image/') ? (
                                <img src={a.dataUrl} alt="" className="h-full w-full object-cover" draggable={false} />
                            ) : (
                                <div className="flex h-full w-full flex-col items-center justify-center gap-1 px-1 text-muted-foreground">
                                    <FileText size={20} />
                                    <span className="w-full truncate text-center text-[10px] leading-3">{a.file.name}</span>
                                </div>
                            )}
                            <button
                                type="button"
                                onClick={() => onRemoveAttachment(i)}
                                aria-label={t('common.remove', 'Remove')}
                                className="absolute right-1 top-1 flex h-5 w-5 items-center justify-center rounded-full bg-black/60 text-white"
                            >
                                <X size={12} strokeWidth={3} />
                            </button>
                        </div>
                    ))}
                </div>
            )}

            <textarea
                ref={taRef}
                value={input}
                onChange={e => onInputChange(e.target.value)}
                placeholder={textareaPlaceholder ?? t('phone.composer.placeholder', 'Message')}
                autoFocus={textareaAutoFocus}
                rows={1}
                enterKeyHint="enter"
                autoCapitalize="sentences"
                className="w-full resize-none bg-transparent px-4 pb-1 pt-3.5 text-[17px] leading-6 text-foreground outline-none placeholder:text-muted-foreground/70"
                style={{ height: LINE_HEIGHT, maxHeight: LINE_HEIGHT * MAX_LINES }}
            />

            <div className="flex items-center gap-1 px-2 pb-2 pt-1">
                <button
                    type="button"
                    onClick={() => {
                        void window.almaHaptics?.selection();
                        setAttachOpen(true);
                    }}
                    aria-label={t('phone.composer.attach', 'Attach')}
                    className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full text-foreground/80 active:bg-muted"
                >
                    <Plus size={22} />
                </button>

                <button
                    type="button"
                    onClick={() => {
                        void window.almaHaptics?.selection();
                        setQuery('');
                        setModelOpen(true);
                    }}
                    className={chip}
                    disabled={options.length === 0}
                >
                    {selected?.providerType && (
                        <ProviderLogo providerType={selected.providerType} icon={selected.providerIcon} className="size-4 text-foreground/70" />
                    )}
                    <span className="truncate">{selected?.label ?? t('phone.composer.model', 'Model')}</span>
                    <ChevronDown size={14} className="shrink-0 text-muted-foreground" />
                </button>

                {supportsReasoning && (
                    <button
                        type="button"
                        onClick={() => {
                            void window.almaHaptics?.selection();
                            setEffortOpen(true);
                        }}
                        className={chip}
                    >
                        <Brain size={16} className="shrink-0 text-foreground/70" />
                        <span className="truncate">
                            {reasoningEffort === 'off' ? t('phone.composer.thinkingOff', 'Off') : (EFFORT_LABEL[reasoningEffort] ?? reasoningEffort)}
                        </span>
                        <ChevronDown size={14} className="shrink-0 text-muted-foreground" />
                    </button>
                )}

                <div className="flex-1" />

                <button
                    type="button"
                    onClick={submit}
                    disabled={!isStreaming && !canSend}
                    aria-label={isStreaming ? t('phone.composer.stop', 'Stop') : t('phone.composer.send', 'Send')}
                    className={cn(
                        'prompt-submit-btn flex h-10 w-10 shrink-0 items-center justify-center rounded-full transition-[background-color,opacity] duration-150',
                        isStreaming ? 'bg-foreground text-background' : 'bg-primary text-primary-foreground disabled:bg-muted disabled:text-muted-foreground/60'
                    )}
                >
                    {isStreaming ? <Square size={16} fill="currentColor" /> : <ArrowUp size={20} strokeWidth={2.5} />}
                </button>
            </div>

            <input ref={imageInputRef} type="file" accept="image/*" multiple hidden onChange={e => void onInputFiles(e)} />
            <input ref={cameraInputRef} type="file" accept="image/*" capture="environment" hidden onChange={e => void onInputFiles(e)} />
            <input ref={fileInputRef} type="file" accept={FILE_ACCEPT} multiple hidden onChange={e => void onInputFiles(e)} />

            <PhoneActionSheet open={attachOpen} onClose={() => setAttachOpen(false)} actions={attachActions} />
            <PhoneActionSheet open={effortOpen} onClose={() => setEffortOpen(false)} title={t('phone.composer.thinking', 'Thinking')} actions={effortActions} />

            <PhoneSheet open={modelOpen} onClose={() => setModelOpen(false)} title={t('phone.composer.model', 'Model')} height="78dvh">
                <div className="px-4 pb-2 pt-1">
                    <label className="flex h-10 items-center gap-2 rounded-[12px] bg-muted px-3 text-[16px]">
                        <Search size={17} className="shrink-0 text-muted-foreground" />
                        <input
                            value={query}
                            onChange={e => setQuery(e.target.value)}
                            placeholder={t('phone.composer.searchModels', 'Search models')}
                            className="min-w-0 flex-1 bg-transparent outline-none placeholder:text-muted-foreground/70"
                            autoCorrect="off"
                            autoCapitalize="none"
                        />
                        {query && (
                            <button type="button" onClick={() => setQuery('')} className="text-muted-foreground" aria-label={t('phone.sheet.cancel', 'Cancel')}>
                                <X size={16} />
                            </button>
                        )}
                    </label>
                </div>
                <div className="flex flex-col gap-6 px-4 pb-6">
                    {grouped.length === 0 && (
                        <p className="py-10 text-center text-[15px] text-muted-foreground">{t('phone.composer.noModels', 'No models yet')}</p>
                    )}
                    {grouped.map(([provider, items]) => (
                        <section key={provider || '_'}>
                            {provider && <div className="mb-2 px-4 text-[13px] font-medium uppercase tracking-wide text-muted-foreground">{provider}</div>}
                            <div className="overflow-hidden rounded-2xl bg-muted/40">
                                {items.map((o, i) => {
                                    const active = o.value === selectedModel;
                                    return (
                                        <button
                                            key={o.value}
                                            type="button"
                                            onClick={() => {
                                                void window.almaHaptics?.selection();
                                                onModelChange(o.value);
                                                setModelOpen(false);
                                            }}
                                            className={cn(
                                                'flex min-h-[50px] w-full items-center gap-3 px-4 py-2.5 text-left active:bg-muted',
                                                i > 0 && 'border-t border-border/50'
                                            )}
                                        >
                                            <ProviderLogo providerType={o.providerType} icon={o.providerIcon} className="size-5 text-foreground/70" />
                                            <span className="flex min-w-0 flex-1 flex-col text-left">
                                                <span className={cn('truncate text-[16px] leading-6', active && 'font-medium')}>{o.label}</span>
                                                {o.description && <span className="truncate text-[13px] leading-5 text-muted-foreground">{o.description}</span>}
                                            </span>
                                            <span className="flex h-5 w-5 shrink-0 items-center justify-center text-primary">
                                                {active ? <Check size={18} strokeWidth={2.5} /> : null}
                                            </span>
                                        </button>
                                    );
                                })}
                            </div>
                        </section>
                    ))}
                </div>
            </PhoneSheet>
        </div>
    );
}
