import { useEffect, useMemo, useRef, useState, type ClipboardEvent, type DragEvent, type KeyboardEvent } from 'react';
import { CornerUpLeft, ImageIcon, X } from 'lucide-react';
import { Trans } from 'react-i18next';
import { PromptInputSubmit } from '@/components/ai-elements/prompt-input';
import { Button } from '@/components/ui/button';
import { LoadingOrb } from '@/components/ui/loading-orb';
import { useI18n } from '@/hooks';
import type { TeamMessage } from '@/services/teamApiClient';
import { cn } from '@/lib/utils';
import { AlmaAvatar } from './TeamAvatar';
import { imageFilesOf, type TeamAttachment } from './teamImages';
import { authorOf, textOf } from './teamText';

/**
 * 频道输入框 — the same shell as the private composer, with the two things
 * a channel adds: a reply target, and whether the team's Alma is asked.
 * `@` completes to the organizer's topics; a draft from this machine's Alma
 * lands here for the person to post or discard. Images come in by button,
 * paste or drop and go out with the post.
 */

/** The `@…` token the caret is in, if any — what the candidate list completes. */
function mentionAtCaret(text: string, caret: number): { start: number; query: string } | null {
    const before = text.slice(0, caret);
    const m = /(^|\s)@([^\s@]*)$/.exec(before);
    if (!m) return null;
    return { start: before.length - m[2].length - 1, query: m[2] };
}

export interface TeamComposerProps {
    /** Display name — '#general' for a channel, the bare title for a shared thread. */
    channelName: string | null;
    value: string;
    onChange: (next: string) => void;
    onSend: () => void;
    sending: boolean;
    disabled: boolean;
    replyTo: TeamMessage | null;
    /** The passage of `replyTo` the person selected, when the reply points at one. */
    replyQuote: string | null;
    onCancelReply: () => void;
    /** Text proposed by this machine's Alma (`alma team submit --draft`). */
    proposed: boolean;
    onDiscardProposed: () => void;
    /** Ask toggle — null when the organizer silenced the team's Alma for members. */
    ask: boolean | null;
    onToggleAsk: () => void;
    /** `@` candidates: the organizer's topics (+ alma unless silenced). */
    mentionables: string[];
    /** One line under the box: a send error, or why Alma stayed quiet. */
    note: { text: string; tone: 'muted' | 'error' } | null;
    textareaRef: React.RefObject<HTMLTextAreaElement>;
    /** Images waiting to go with the post (owned by the page so a send can clear them). */
    attachments: TeamAttachment[];
    onAddFiles: (files: File[]) => void;
    onRemoveAttachment: (id: string) => void;
}

export function TeamComposer({
    channelName,
    value,
    onChange,
    onSend,
    sending,
    disabled,
    replyTo,
    replyQuote,
    onCancelReply,
    proposed,
    onDiscardProposed,
    ask,
    onToggleAsk,
    mentionables,
    note,
    textareaRef,
    attachments,
    onAddFiles,
    onRemoveAttachment,
}: TeamComposerProps) {
    const { t } = useI18n();
    const [caret, setCaret] = useState(0);
    const [highlight, setHighlight] = useState(0);
    // Escape hides the list for the text as it stands; typing on brings it back.
    const [dismissedFor, setDismissedFor] = useState<string | null>(null);
    const mention = useMemo(() => mentionAtCaret(value, caret), [value, caret]);
    const candidates = useMemo(() => {
        if (!mention || dismissedFor === value) return [];
        const q = mention.query.toLowerCase();
        return mentionables.filter(c => c.toLowerCase().includes(q)).slice(0, 8);
    }, [mention, mentionables, dismissedFor, value]);
    useEffect(() => setHighlight(0), [candidates.length, mention?.query]);

    const complete = (candidate: string) => {
        if (!mention) return;
        // `@alma` / `@keyword` read as an address; an alma:// ref goes in bare (the host matches it verbatim).
        const insert = candidate.startsWith('alma://') ? candidate : `@${candidate}`;
        const next = `${value.slice(0, mention.start)}${insert} ${value.slice(caret)}`;
        onChange(next);
        const pos = mention.start + insert.length + 1;
        requestAnimationFrame(() => {
            const el = textareaRef.current;
            if (!el) return;
            el.focus();
            el.setSelectionRange(pos, pos);
            setCaret(pos);
        });
    };

    const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
        if (e.nativeEvent.isComposing) return;
        if (candidates.length > 0) {
            if (e.key === 'ArrowDown') {
                e.preventDefault();
                setHighlight(h => (h + 1) % candidates.length);
                return;
            }
            if (e.key === 'ArrowUp') {
                e.preventDefault();
                setHighlight(h => (h - 1 + candidates.length) % candidates.length);
                return;
            }
            if (e.key === 'Tab' || e.key === 'Enter') {
                e.preventDefault();
                complete(candidates[highlight] ?? candidates[0]);
                return;
            }
            if (e.key === 'Escape') {
                e.preventDefault();
                setDismissedFor(value);
                return;
            }
        }
        if (e.key === 'Enter' && !e.shiftKey) {
            e.preventDefault();
            onSend();
        }
    };

    const uploading = attachments.some(a => !a.uploaded && !a.error);
    const ready = attachments.filter(a => a.uploaded).length;
    const canSend = (value.trim().length > 0 || ready > 0) && !uploading && !disabled && !sending;
    const contextRef = useRef<HTMLDivElement>(null);
    const fileInputRef = useRef<HTMLInputElement>(null);
    const [dragging, setDragging] = useState(false);
    const dragDepth = useRef(0);

    const onPaste = (e: ClipboardEvent<HTMLTextAreaElement>) => {
        const files = imageFilesOf(e.clipboardData);
        if (files.length === 0 || disabled) return;
        e.preventDefault();
        onAddFiles(files);
    };
    const hasFiles = (e: DragEvent) => Array.from(e.dataTransfer?.types || []).includes('Files');
    const onDragEnter = (e: DragEvent) => {
        if (!hasFiles(e) || disabled) return;
        e.preventDefault();
        dragDepth.current += 1;
        setDragging(true);
    };
    const onDragLeave = (e: DragEvent) => {
        if (!hasFiles(e)) return;
        dragDepth.current = Math.max(0, dragDepth.current - 1);
        if (dragDepth.current === 0) setDragging(false);
    };
    const onDrop = (e: DragEvent) => {
        if (!hasFiles(e)) return;
        e.preventDefault();
        dragDepth.current = 0;
        setDragging(false);
        if (disabled) return;
        const files = imageFilesOf(e.dataTransfer);
        if (files.length > 0) onAddFiles(files);
    };

    return (
        <div className="shrink-0 px-6 pb-5 pt-2">
            <div className="relative mx-auto max-w-3xl">
                {candidates.length > 0 && (
                    <div
                        role="listbox"
                        aria-label={t('team.composer.mentionCandidates')}
                        className="absolute bottom-full left-3 z-10 mb-2 min-w-40 rounded-lg border bg-popover p-1 text-sm shadow-md"
                    >
                        {candidates.map((c, i) => (
                            <button
                                key={c}
                                type="button"
                                role="option"
                                aria-selected={i === highlight}
                                onMouseDown={e => e.preventDefault()}
                                onMouseEnter={() => setHighlight(i)}
                                onClick={() => complete(c)}
                                className={cn(
                                    'flex w-full items-center gap-2 rounded-md px-2 py-1 text-left',
                                    i === highlight ? 'bg-muted text-foreground' : 'text-muted-foreground'
                                )}
                            >
                                {c === 'alma' && <AlmaAvatar size={16} />}
                                <span className={cn('flex-1 truncate text-left', c.startsWith('alma://') && 'font-mono text-xs')}>
                                    {c.startsWith('alma://') ? c : `@${c}`}
                                </span>
                            </button>
                        ))}
                    </div>
                )}

                <div
                    onDragEnter={onDragEnter}
                    onDragOver={e => hasFiles(e) && e.preventDefault()}
                    onDragLeave={onDragLeave}
                    onDrop={onDrop}
                    className={cn(
                        'overflow-hidden rounded-[calc(1.375rem+1px)] border bg-background shadow-sm transition-colors focus-within:border-foreground/20',
                        dragging && 'border-foreground/40 bg-muted/40'
                    )}
                >
                    {(replyTo || proposed) && (
                        <div ref={contextRef} className="flex items-center gap-2 px-4 pt-3 text-xs text-muted-foreground">
                            {replyTo ? (
                                <>
                                    <CornerUpLeft size={12} className="shrink-0" />
                                    <span className="shrink-0">
                                        <Trans
                                            i18nKey="team.composer.replyingTo"
                                            values={{ name: authorOf(replyTo) }}
                                            components={{ name: <span className="text-foreground" /> }}
                                        />
                                    </span>
                                    <span className="min-w-0 flex-1 truncate text-left">{(replyQuote ?? textOf(replyTo)).slice(0, 120)}</span>
                                    <button
                                        type="button"
                                        aria-label={t('team.composer.cancelReply')}
                                        onClick={onCancelReply}
                                        className="shrink-0 transition-colors hover:text-foreground"
                                    >
                                        <X size={12} />
                                    </button>
                                </>
                            ) : (
                                <>
                                    <AlmaAvatar size={14} />
                                    <span className="min-w-0 flex-1 truncate text-left">{t('team.composer.draftedByAlma')}</span>
                                    <button type="button" onClick={onDiscardProposed} className="shrink-0 transition-colors hover:text-foreground">
                                        {t('team.composer.discard')}
                                    </button>
                                </>
                            )}
                        </div>
                    )}
                    {attachments.length > 0 && (
                        <div className="flex flex-wrap gap-2 px-4 pt-3">
                            {attachments.map(a => (
                                <div key={a.id} className="group/att relative" title={a.error ?? a.file.name}>
                                    <img
                                        src={a.preview}
                                        alt={a.file.name}
                                        draggable={false}
                                        className={cn(
                                            'block size-14 rounded-lg border border-border/60 object-cover',
                                            !a.uploaded && 'opacity-50',
                                            a.error && 'border-destructive'
                                        )}
                                    />
                                    {!a.uploaded && !a.error && (
                                        <div className="pointer-events-none absolute inset-0 flex items-center justify-center">
                                            <LoadingOrb kind="thinking" label={t('team.composer.uploading')} cssSize={16} />
                                        </div>
                                    )}
                                    <button
                                        type="button"
                                        aria-label={t('team.composer.removeAttachment', { name: a.file.name })}
                                        onClick={() => onRemoveAttachment(a.id)}
                                        className="absolute -right-1.5 -top-1.5 flex size-5 items-center justify-center rounded-full border bg-background text-muted-foreground opacity-0 shadow-sm transition-opacity hover:text-foreground focus-visible:opacity-100 group-hover/att:opacity-100"
                                    >
                                        <X size={11} />
                                    </button>
                                </div>
                            ))}
                        </div>
                    )}
                    <textarea
                        ref={textareaRef}
                        value={value}
                        rows={1}
                        onPaste={onPaste}
                        onChange={e => {
                            onChange(e.target.value);
                            setCaret(e.target.selectionStart ?? e.target.value.length);
                        }}
                        onSelect={e => setCaret((e.target as HTMLTextAreaElement).selectionStart ?? 0)}
                        onKeyDown={onKeyDown}
                        placeholder={
                            channelName
                                ? attachments.length > 0
                                    ? t('team.composer.placeholderWithImages')
                                    : t('team.composer.placeholder', { channel: channelName })
                                : ''
                        }
                        disabled={disabled}
                        className="field-sizing-content block max-h-[200px] w-full resize-none bg-transparent px-4 pb-1 pt-3 text-sm leading-6 outline-none placeholder:text-muted-foreground/60"
                    />
                    <div className="flex items-center gap-2 px-2 pb-2 pl-3">
                        {ask === null ? (
                            <span className="flex items-center gap-1.5 px-1.5 text-xs text-muted-foreground" title={t('team.composer.silentHint')}>
                                <AlmaAvatar size={14} className="opacity-50" />
                                {t('team.composer.silent')}
                            </span>
                        ) : (
                            <button
                                type="button"
                                aria-pressed={ask}
                                title={ask ? t('team.composer.askOnHint') : t('team.composer.askOffHint')}
                                onClick={onToggleAsk}
                                className={cn(
                                    'flex h-7 items-center gap-1.5 rounded-md px-1.5 text-xs transition-colors hover:bg-muted/50',
                                    ask ? 'text-foreground' : 'text-muted-foreground hover:text-foreground'
                                )}
                            >
                                <AlmaAvatar size={14} className={cn(!ask && 'opacity-60')} />
                                {ask ? t('team.composer.almaWillAnswer') : t('team.composer.askAlma')}
                            </button>
                        )}
                        <input
                            ref={fileInputRef}
                            type="file"
                            accept="image/*"
                            multiple
                            className="hidden"
                            onChange={e => {
                                const files = Array.from(e.target.files || []);
                                e.target.value = '';
                                if (files.length > 0) onAddFiles(files);
                            }}
                        />
                        <Button
                            type="button"
                            variant="ghost"
                            size="icon-sm"
                            aria-label={t('team.composer.addImage')}
                            title={t('team.composer.addImageHint')}
                            disabled={disabled}
                            onClick={() => fileInputRef.current?.click()}
                            className="text-muted-foreground hover:text-foreground"
                        >
                            <ImageIcon className="size-4" />
                        </Button>
                        <span className="flex-1" />
                        <PromptInputSubmit
                            size="icon"
                            status={sending ? 'submitted' : undefined}
                            disabled={!canSend}
                            aria-label={t('team.composer.post')}
                            onClick={e => {
                                e.preventDefault();
                                onSend();
                            }}
                        />
                    </div>
                </div>
                {note && <div className={cn('mt-1.5 px-4 text-xs', note.tone === 'error' ? 'text-destructive' : 'text-muted-foreground')}>{note.text}</div>}
            </div>
        </div>
    );
}
