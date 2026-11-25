// Text, images and files for the agent. Files go up to the computer first,
// and the message carries their paths there. A port of the iOS client's
// AgentComposer.

import { forwardRef, useEffect, useImperativeHandle, useMemo, useRef, useState } from 'react';
import { ArrowUp, FileText, Loader2, Paperclip, Sparkles, X } from 'lucide-react';
import { AnimatePresence, motion } from 'framer-motion';
import useSWR from 'swr';
import { PromptsPicker, type PickerSelectResult } from '@/components/PromptsPicker';
import { Button } from '@/components/ui/button';
import { ContextMenu, ContextMenuContent, ContextMenuItem, ContextMenuTrigger } from '@/components/ui/context-menu';
import { useI18n } from '@/hooks/useI18n';
import { cn } from '@/lib/utils';
import type { AgentsStore } from '@/lib/herdr/agentsStore';
import {
    builtinSlashCommands,
    matchSlashCommands,
    mergeSlashCommands,
    parseSlashCommands,
    slashQuery,
    type HerdrSlashCommand,
} from '@/lib/herdr/agentCommands';
import { paneAgentName, type HerdrPane } from '@/lib/herdr/models';
import { AnnotateDialog, type Annotated } from './AnnotateDialog';
import { KeyStrip, KeysToggle } from './ScreenView';
import { ENTER, LEAVE, Reveal, SPRING } from './motion';

interface Attachment {
    id: string;
    /** An image's preview; a file shows its name instead. */
    thumbnail: string | null;
    name: string | null;
    /** Where it landed on the computer, once uploaded. */
    path: string | null;
}

const MAX_ATTACHMENTS = 6;
const MAX_FILE = 30_000_000;

const errorText = (e: unknown) => (e instanceof Error ? e.message : String(e));
/** The computer's refusal of a message while the agent's screen asks a question a message would answer. */
const answersFirst = (e: unknown) => errorText(e).includes('answer the question on screen first');

const NO_COMMANDS: HerdrSlashCommand[] = [];

/**
 * The agent's commands for the "/" list: its built-ins at once, and the
 * custom commands and skills its computer finds, asked for once "/" is typed.
 */
function useSlashCommands(store: AgentsStore, pane: HerdrPane, asked: boolean): HerdrSlashCommand[] {
    const agent = pane.sessionAgent ?? pane.agent;
    const builtins = builtinSlashCommands(agent);
    const { data } = useSWR<HerdrSlashCommand[]>(
        asked && agent && builtins.length ? ['herdr-commands', store.backend.hostId, pane.id, agent] : null,
        async () => {
            const r = await store.backend.get(`/api/herdr/commands?${new URLSearchParams({ pane: pane.id, agent: agent ?? '' })}`);
            // An older Alma on that computer has no list to give.
            return r.ok ? parseSlashCommands(r.json) : NO_COMMANDS;
        },
        { revalidateOnFocus: false, dedupingInterval: 60_000, shouldRetryOnError: false }
    );
    return useMemo(() => mergeSlashCommands(builtins, data ?? NO_COMMANDS), [builtins, data]);
}

// What's typed and attached but not sent, per pane, so leaving the page (or
// the pane) and coming back finds it still there. Attachments live only as
// long as the window; the text is kept across restarts too.
interface Draft {
    text: string;
    attachments: Attachment[];
}
const drafts = new Map<string, Draft>();
const TEXT_KEY = (key: string) => `herdr.composer.draft:${key}`;

function loadDraft(key: string): Draft {
    const kept = drafts.get(key);
    if (kept) return kept;
    let text = '';
    try {
        text = localStorage.getItem(TEXT_KEY(key)) ?? '';
    } catch {
        // storage unavailable: the draft lasts only while the window does
    }
    return { text, attachments: [] };
}

function saveDraft(key: string, draft: Draft) {
    if (draft.text || draft.attachments.length) drafts.set(key, draft);
    else drafts.delete(key);
    try {
        if (draft.text) localStorage.setItem(TEXT_KEY(key), draft.text);
        else localStorage.removeItem(TEXT_KEY(key));
    } catch {
        // storage unavailable: the draft lasts only while the window does
    }
}

/** An upload that finishes after the composer has gone lands in the kept draft. */
function patchDraftAttachments(key: string, change: (list: Attachment[]) => Attachment[]) {
    const kept = drafts.get(key);
    if (kept) saveDraft(key, { ...kept, attachments: change(kept.attachments) });
}

export interface ComposerHandle {
    focus(): void;
    /** Mark up an image; it comes back as an attachment, with words for it. */
    annotate(src: string): void;
    /** Takes an image already marked up elsewhere (the lightbox) as if from the annotate dialog. */
    attachAnnotated(annotated: Annotated): void;
}

export const Composer = forwardRef<
    ComposerHandle,
    { store: AgentsStore; pane: HerdrPane; placeholder: string; suggestion: string | null; onSent: (message: string) => void }
>(function Composer({ store, pane, placeholder, suggestion, onSent }, ref) {
    const { t } = useI18n();
    const draftKey = `${store.backend.hostId}:${pane.id}`;
    const [initial] = useState(() => loadDraft(draftKey));
    const [text, setText] = useState(initial.text);
    const [attachments, setAttachmentsState] = useState<Attachment[]>(initial.attachments);
    const mounted = useRef(true);
    useEffect(() => {
        mounted.current = true;
        return () => {
            mounted.current = false;
        };
    }, []);
    useEffect(() => saveDraft(draftKey, { text, attachments }), [draftKey, text, attachments]);
    // Upload results may come back after the composer unmounts; then they patch the kept draft.
    const setAttachments = (change: (list: Attachment[]) => Attachment[]) => {
        if (mounted.current) setAttachmentsState(change);
        else patchDraftAttachments(draftKey, change);
    };
    const [sending, setSending] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [showKeys, setShowKeys] = useState(false);
    const [dragging, setDragging] = useState(false);
    const field = useRef<HTMLTextAreaElement>(null);
    const picker = useRef<HTMLInputElement>(null);
    // "/" lists the agent's commands while the message is just a command name;
    // Esc or a click outside closes the list until the "/" is deleted and typed
    // again — typing on after it must not bring it back.
    const query = attachments.length ? null : slashQuery(text);
    const commands = useSlashCommands(store, pane, query !== null);
    const matches = useMemo(() => (query === null ? NO_COMMANDS : matchSlashCommands(commands, query)), [commands, query]);
    // The picker writes the hint in <>.
    const pickerCommands = useMemo(
        () => matches.map(c => ({ name: c.name, description: c.description, input: c.hint ? { hint: c.hint.replace(/^<(.*)>$/, '$1') } : null })),
        [matches]
    );
    const [closed, setClosed] = useState(false);
    useEffect(() => {
        if (query === null) setClosed(false);
    }, [query]);
    const commandsOpen = matches.length > 0 && !closed;
    const pickedCommand = (result: PickerSelectResult) => {
        if (result.type !== 'acp-command') return;
        setText(`/${result.command.name} `);
        requestAnimationFrame(() => {
            fit();
            const el = field.current;
            el?.focus();
            el?.setSelectionRange(el.value.length, el.value.length);
        });
    };
    // The image being marked up, and the attachment it will replace.
    const [annotating, setAnnotating] = useState<{ src: string; replace: string | null } | null>(null);

    const attachAnnotated = useRef<(annotated: Annotated) => void>(() => {});
    useImperativeHandle(
        ref,
        () => ({
            focus: () => field.current?.focus(),
            annotate: src => setAnnotating({ src, replace: null }),
            attachAnnotated: annotated => attachAnnotated.current(annotated),
        }),
        []
    );

    const fit = () => {
        const el = field.current;
        if (!el) return;
        el.style.height = 'auto';
        el.style.height = `${Math.min(el.scrollHeight, 220)}px`;
    };

    // A restored draft needs its height up front, not on the first keystroke.
    useEffect(() => {
        if (initial.text) fit();
    }, [initial]);

    const canSend = !sending && attachments.every(a => a.path) && (!!text.trim() || attachments.length > 0);

    const upload = async (file: Blob, mime: string, name: string | null, thumbnail: string | null, replace: string | null = null) => {
        const id = crypto.randomUUID();
        const added = { id, thumbnail, name, path: null };
        setAttachments(list =>
            replace && list.some(a => a.id === replace)
                ? list.map(a => (a.id === replace ? added : a))
                : list.length >= MAX_ATTACHMENTS
                  ? list
                  : [...list, added]
        );
        try {
            const path = await store.upload(file, mime, name ?? undefined);
            setAttachments(list => list.map(a => (a.id === id ? { ...a, path } : a)));
        } catch (e) {
            setAttachments(list => list.filter(a => a.id !== id));
            setError(errorText(e));
        }
    };

    /** A pasted or dropped image goes up as is, unnamed; anything else under its own name, which the agent sees. */
    const attach = (files: File[]) => {
        setError(null);
        for (const file of files.slice(0, MAX_ATTACHMENTS - attachments.length)) {
            if (file.size > MAX_FILE) {
                setError(t('herdr.composer.tooBig', { name: file.name }));
                continue;
            }
            // Nothing to send, and a dropped folder looks the same.
            if (file.size === 0) {
                setError(t('herdr.composer.empty', { name: file.name }));
                continue;
            }
            const image = file.type.startsWith('image/');
            const pasted = image && (!file.name || file.name === 'image.png');
            void upload(file, file.type || 'application/octet-stream', pasted ? null : file.name, image ? URL.createObjectURL(file) : null);
        }
    };

    const annotated = ({ image, draft }: Annotated) => {
        const replace = annotating?.replace ?? null;
        setAnnotating(null);
        setError(null);
        void upload(image, 'image/png', null, URL.createObjectURL(image), replace);
        if (draft) setText(old => (old.trim() ? `${old.trimEnd()}\n\n${draft}` : draft));
        requestAnimationFrame(() => {
            fit();
            field.current?.focus();
        });
    };

    attachAnnotated.current = annotated;

    const send = (message: string) => {
        if (!message || sending) return;
        setSending(true);
        setError(null);
        void (async () => {
            try {
                await store.prompt(pane, message);
                setText('');
                setAttachments(() => []);
                onSent(message);
            } catch (e) {
                setError(answersFirst(e) ? t('herdr.composer.answerFirst', { name: paneAgentName(pane) }) : errorText(e));
            } finally {
                setSending(false);
            }
        })();
    };

    const submit = () => {
        if (!canSend) return;
        // A path with a space in it is quoted, so it stays one path.
        const paths = attachments.flatMap(a => (a.path ? [a.path.includes(' ') ? `"${a.path}"` : a.path] : []));
        send([...paths, text.trim()].filter(Boolean).join(' '));
    };

    return (
        <div
            className="flex flex-col gap-2"
            onDragOver={e => {
                if (e.dataTransfer.types.includes('Files')) {
                    e.preventDefault();
                    setDragging(true);
                }
            }}
            onDragLeave={() => setDragging(false)}
            onDrop={e => {
                setDragging(false);
                if (!e.dataTransfer.files.length) return;
                e.preventDefault();
                attach([...e.dataTransfer.files]);
            }}
        >
            {showKeys && <KeyStrip send={keys => void store.sendKeys(pane, keys).catch(() => {})} />}
            <AnimatePresence initial={false}>
                {suggestion && !text && !attachments.length && (
                    <motion.div
                        key={suggestion}
                        initial={{ opacity: 0, y: 6 }}
                        animate={{ opacity: 1, y: 0, transition: ENTER }}
                        exit={{ opacity: 0, transition: LEAVE }}
                    >
                        <ContextMenu>
                            <ContextMenuTrigger asChild>
                                <button
                                    type="button"
                                    disabled={sending}
                                    onClick={() => send(suggestion)}
                                    title={t('herdr.composer.suggestionHint')}
                                    className="group flex w-full items-center gap-2 rounded-[12px] bg-background px-3.5 py-2 text-left text-[13px] text-foreground/80 shadow-[0_0_0_0.5px_var(--border)] transition-[color,transform] duration-150 ease-out hover:text-foreground active:scale-[0.99] dark:bg-foreground/[0.04]"
                                >
                                    <Sparkles className="size-3.5 shrink-0 text-muted-foreground" />
                                    <span className="line-clamp-2 min-w-0 flex-1 text-left">{suggestion}</span>
                                    <ArrowUp className="size-4 shrink-0 rounded-full bg-foreground/[0.07] p-0.5 text-muted-foreground" strokeWidth={2.5} />
                                </button>
                            </ContextMenuTrigger>
                            <ContextMenuContent>
                                <ContextMenuItem className="focus:bg-muted focus:text-foreground" onSelect={() => send(suggestion)}>
                                    {t('herdr.composer.send')}
                                </ContextMenuItem>
                                <ContextMenuItem
                                    className="focus:bg-muted focus:text-foreground"
                                    onSelect={() => {
                                        setText(suggestion);
                                        requestAnimationFrame(() => field.current?.focus());
                                    }}
                                >
                                    {t('herdr.composer.edit')}
                                </ContextMenuItem>
                            </ContextMenuContent>
                        </ContextMenu>
                    </motion.div>
                )}
            </AnimatePresence>
            {error && <div className="px-1 text-left text-[12px] text-destructive">{error}</div>}
            <div
                className={cn(
                    'relative flex flex-col rounded-[14px] bg-background shadow-[0_0_0_0.5px_var(--border),0_1px_3px_rgba(0,0,0,0.04)] transition-shadow focus-within:shadow-[0_0_0_1px_var(--border),0_1px_3px_rgba(0,0,0,0.06)] dark:bg-foreground/[0.04]',
                    dragging && 'outline-1 outline-dashed outline-foreground/40'
                )}
            >
                <PromptsPicker
                    open={commandsOpen}
                    onOpenChange={open => !open && setClosed(true)}
                    onSelect={pickedCommand}
                    searchValue=""
                    includePrompts={false}
                    acpCommands={pickerCommands}
                />
                <Reveal open={attachments.length > 0} className="relative flex gap-2 overflow-x-auto px-3 pt-3">
                    <AnimatePresence initial={false} mode="popLayout">
                        {attachments.map(a => (
                            <motion.div
                                key={a.id}
                                layout="position"
                                initial={{ opacity: 0, scale: 0.9 }}
                                animate={{ opacity: 1, scale: 1, transition: ENTER }}
                                exit={{ opacity: 0, scale: 0.9, transition: LEAVE }}
                                transition={{ layout: SPRING }}
                                className="group relative shrink-0"
                            >
                                {a.thumbnail ? (
                                    <button
                                        type="button"
                                        disabled={!a.path}
                                        onClick={() => a.thumbnail && setAnnotating({ src: a.thumbnail, replace: a.id })}
                                        title={t('herdr.annotate.action')}
                                        className="block cursor-pointer disabled:cursor-default"
                                    >
                                        <img src={a.thumbnail} alt="" className="size-14 rounded-xl border border-border/60 object-cover" />
                                    </button>
                                ) : (
                                    <div className="flex h-14 w-[84px] flex-col items-center justify-center gap-1 rounded-xl bg-muted/60 px-1.5">
                                        <FileText className="size-4 text-muted-foreground" />
                                        <span className="w-full truncate text-center text-[10.5px]">{a.name ?? t('herdr.composer.file')}</span>
                                    </div>
                                )}
                                {!a.path && (
                                    <div className="absolute inset-0 flex items-center justify-center rounded-xl bg-background/50">
                                        <Loader2 className="size-4 animate-spin" />
                                    </div>
                                )}
                                <button
                                    type="button"
                                    onClick={() => setAttachments(list => list.filter(x => x.id !== a.id))}
                                    aria-label={t('herdr.composer.remove')}
                                    className="absolute -top-1.5 -right-1.5 flex size-[18px] items-center justify-center rounded-full bg-foreground/75 text-background opacity-0 transition-opacity group-hover:opacity-100"
                                >
                                    <X className="size-3" strokeWidth={2.5} />
                                </button>
                            </motion.div>
                        ))}
                    </AnimatePresence>
                </Reveal>
                <textarea
                    ref={field}
                    rows={1}
                    value={text}
                    onChange={e => {
                        setText(e.target.value);
                        fit();
                    }}
                    onKeyDown={e => {
                        if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
                            e.preventDefault();
                            submit();
                        }
                    }}
                    onPaste={e => {
                        const files = [...e.clipboardData.files];
                        if (!files.length) return;
                        e.preventDefault();
                        attach(files);
                    }}
                    placeholder={placeholder}
                    className="max-h-[220px] min-h-[44px] w-full resize-none bg-transparent px-4 pt-3 pb-1 text-[14px] leading-[1.5] outline-none placeholder:text-muted-foreground/60"
                />
                <div className="flex items-center gap-1 px-2 pb-2">
                    <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        className="rounded-full"
                        disabled={attachments.length >= MAX_ATTACHMENTS}
                        onClick={() => picker.current?.click()}
                        aria-label={t('herdr.composer.attach')}
                        title={t('herdr.composer.attach')}
                    >
                        <Paperclip className="size-4" />
                    </Button>
                    <KeysToggle on={showKeys} onToggle={() => setShowKeys(s => !s)} />
                    <span className="flex-1" />
                    <Button
                        type="button"
                        size="icon-sm"
                        className="size-7 rounded-full bg-foreground text-background shadow-none transition-[background-color,color,transform] duration-150 ease-out hover:bg-foreground/85 active:scale-[0.9] disabled:bg-foreground/[0.08] disabled:text-muted-foreground disabled:opacity-100"
                        disabled={!canSend}
                        onClick={submit}
                        aria-label={t('herdr.composer.send')}
                    >
                        {sending ? <Loader2 className="size-3.5 animate-spin" /> : <ArrowUp className="size-3.5" strokeWidth={2.5} />}
                    </Button>
                </div>
            </div>
            <AnnotateDialog src={annotating?.src ?? null} onClose={() => setAnnotating(null)} onDone={annotated} />
            <input
                ref={picker}
                type="file"
                multiple
                hidden
                onChange={e => {
                    attach([...(e.target.files ?? [])]);
                    e.target.value = '';
                }}
            />
        </div>
    );
});
