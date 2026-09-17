import { useCallback, useEffect, useRef, useState } from 'react';
import { useSetAtom } from 'jotai';
import { AtSign, Loader2, Quote } from 'lucide-react';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { useI18n, useSettings } from '@/hooks';
import { referencesApiClient } from '@/services';
import { makeReferenceInsert, pendingReferenceInsertAtom } from '@/atoms/references';
import { sanitizeReferenceLabel } from '@/lib/references/core';
import { normalizeSelectionActions } from '@/lib/references/selectionActions';

interface SelectionState {
    text: string;
    messageId: string;
    left: number;
    top: number;
}

const MIN_SELECTION_CHARS = 3;
const MAX_SELECTION_CHARS = 20000;

function findMessageId(node: Node | null): string | null {
    let el: HTMLElement | null = node instanceof HTMLElement ? node : (node?.parentElement ?? null);
    while (el) {
        const id = el.getAttribute('data-message-id');
        if (id) return id;
        el = el.parentElement;
    }
    return null;
}

/**
 * Floating "reference this selection" affordance. Select text inside any
 * message bubble → a small button appears above the selection; clicking it
 * captures the text as a snippet object (alma://snippet/<id>) and drops an
 * @token into the composer. The snippet is a first-class object, so it can
 * be resolved and back-linked later even if the source message is edited.
 */
export function SelectionReferenceToolbar({ threadId }: { threadId: string | null | undefined }) {
    const { t } = useI18n();
    const { settings } = useSettings();
    const actions = normalizeSelectionActions(settings?.chat?.selectionActions);
    const [state, setState] = useState<SelectionState | null>(null);
    const [pendingSelection, setPendingSelection] = useState<SelectionState | null>(null);
    const [title, setTitle] = useState('');
    const [busy, setBusy] = useState(false);
    const setPendingInsert = useSetAtom(pendingReferenceInsertAtom);
    const buttonRef = useRef<HTMLButtonElement>(null);
    const inputRef = useRef<HTMLInputElement>(null);

    useEffect(() => {
        if (!threadId) return;
        let raf = 0;
        const evaluate = () => {
            const selection = window.getSelection();
            if (!selection || selection.isCollapsed || selection.rangeCount === 0) {
                setState(null);
                return;
            }
            const text = selection.toString().trim();
            if (text.length < MIN_SELECTION_CHARS || text.length > MAX_SELECTION_CHARS) {
                setState(null);
                return;
            }
            const range = selection.getRangeAt(0);
            const startMessage = findMessageId(range.startContainer);
            const endMessage = findMessageId(range.endContainer);
            if (!startMessage || startMessage !== endMessage) {
                setState(null);
                return;
            }
            // Ignore selections inside the composer / inputs.
            const anchorEl = range.startContainer instanceof HTMLElement ? range.startContainer : range.startContainer.parentElement;
            if (anchorEl?.closest('textarea, input, [contenteditable="true"], [data-slot="prompt-input"]')) {
                setState(null);
                return;
            }
            const rect = range.getBoundingClientRect();
            if (!rect || (rect.width === 0 && rect.height === 0)) {
                setState(null);
                return;
            }
            setState({ text, messageId: startMessage, left: rect.left + rect.width / 2, top: rect.top });
        };
        const onMouseUp = () => {
            cancelAnimationFrame(raf);
            raf = requestAnimationFrame(() => setTimeout(evaluate, 0));
        };
        const onSelectionChange = () => {
            const selection = window.getSelection();
            if (!selection || selection.isCollapsed) setState(null);
        };
        const onKeyUp = (e: KeyboardEvent) => {
            if (e.shiftKey || e.key === 'Shift') onMouseUp();
        };
        const onScroll = () => setState(null);
        document.addEventListener('mouseup', onMouseUp);
        document.addEventListener('keyup', onKeyUp);
        document.addEventListener('selectionchange', onSelectionChange);
        window.addEventListener('scroll', onScroll, true);
        return () => {
            cancelAnimationFrame(raf);
            document.removeEventListener('mouseup', onMouseUp);
            document.removeEventListener('keyup', onKeyUp);
            document.removeEventListener('selectionchange', onSelectionChange);
            window.removeEventListener('scroll', onScroll, true);
        };
    }, [threadId]);

    const handleOpenDialog = useCallback(() => {
        if (!state || !threadId) return;
        setPendingSelection(state);
        setTitle('');
        setState(null);
        window.getSelection()?.removeAllRanges();
        setTimeout(() => inputRef.current?.focus(), 60);
    }, [state, threadId]);

    const handleCreate = useCallback(async () => {
        if (!pendingSelection || !threadId || busy) return;
        setBusy(true);
        try {
            const name = title.trim();
            const created = await referencesApiClient.createSnippet({
                threadId,
                messageId: pendingSelection.messageId,
                text: pendingSelection.text,
                title: name || null,
            });
            const label = sanitizeReferenceLabel(name || pendingSelection.text.split('\n')[0].slice(0, 40));
            setPendingInsert(makeReferenceInsert({ label, uri: created.uri, kind: 'snippet' }));
            setPendingSelection(null);
            toast.success(t('references.actions.snippetCaptured'));
        } catch (err) {
            toast.error(err instanceof Error ? err.message : String(err));
        } finally {
            setBusy(false);
        }
    }, [pendingSelection, threadId, busy, title, setPendingInsert, t]);

    // A custom action skips the naming dialog: the selection becomes an
    // unnamed snippet and the composer sends `prompt @snippet` as the user's
    // question (or, over a draft, appends it for them to send).
    const handleAction = useCallback(
        async (prompt: string) => {
            if (!state || !threadId || busy) return;
            const selection = state;
            setState(null);
            window.getSelection()?.removeAllRanges();
            setBusy(true);
            try {
                const created = await referencesApiClient.createSnippet({ threadId, messageId: selection.messageId, text: selection.text, title: null });
                const label = sanitizeReferenceLabel(selection.text.split('\n')[0].slice(0, 40));
                setPendingInsert(makeReferenceInsert({ label, uri: created.uri, kind: 'snippet' }, { submitPrompt: prompt }));
            } catch (err) {
                toast.error(err instanceof Error ? err.message : String(err));
            } finally {
                setBusy(false);
            }
        },
        [state, threadId, busy, setPendingInsert]
    );

    const top = state ? Math.max(8, state.top - 36) : 0;
    const left = state ? Math.min(Math.max(60, state.left), window.innerWidth - 60) : 0;

    return (
        <>
            {state ? (
                <div
                    role="toolbar"
                    onMouseDown={e => e.preventDefault()}
                    style={{ position: 'fixed', top, left, transform: 'translateX(-50%)', zIndex: 60 }}
                    className="flex items-stretch divide-x divide-border rounded-md border border-border bg-popover text-xs font-medium text-popover-foreground shadow-md"
                >
                    <button
                        ref={buttonRef}
                        type="button"
                        onClick={handleOpenDialog}
                        className="flex items-center gap-1.5 rounded-l-md px-2 py-1 transition-colors last:rounded-r-md hover:bg-muted"
                        aria-label={t('references.actions.referenceSelection')}
                    >
                        <AtSign size={12} />
                        {t('references.actions.referenceSelection')}
                    </button>
                    {actions.map(action => (
                        <button
                            key={action.label}
                            type="button"
                            onClick={() => void handleAction(action.prompt)}
                            className="flex items-center gap-1.5 px-2 py-1 transition-colors last:rounded-r-md hover:bg-muted"
                        >
                            <AtSign size={12} />
                            {action.label}
                        </button>
                    ))}
                </div>
            ) : null}

            <Dialog
                open={Boolean(pendingSelection)}
                onOpenChange={open => {
                    if (!open && !busy) setPendingSelection(null);
                }}
            >
                <DialogContent className="max-w-[440px]">
                    <DialogHeader>
                        <DialogTitle className="flex items-center gap-2 text-sm font-medium">
                            <Quote size={15} />
                            {t('references.selectionSnippet.title')}
                        </DialogTitle>
                    </DialogHeader>
                    <div className="space-y-3 px-6 py-2">
                        <div className="space-y-1.5">
                            <label className="text-xs font-medium text-muted-foreground">{t('references.snippetDialog.nameLabel')}</label>
                            <Input
                                ref={inputRef}
                                value={title}
                                maxLength={80}
                                onChange={e => setTitle(e.target.value)}
                                placeholder={t('references.selectionSnippet.namePlaceholder')}
                                onKeyDown={e => {
                                    if (e.key === 'Enter' && !e.nativeEvent.isComposing) void handleCreate();
                                }}
                            />
                        </div>
                        <p className="line-clamp-3 whitespace-pre-wrap text-xs leading-relaxed text-muted-foreground">{pendingSelection?.text}</p>
                        <p className="text-xs text-muted-foreground">{t('references.selectionSnippet.hint')}</p>
                    </div>
                    <DialogFooter>
                        <Button variant="ghost" onClick={() => setPendingSelection(null)} disabled={busy}>
                            {t('common.cancel')}
                        </Button>
                        <Button onClick={() => void handleCreate()} disabled={busy}>
                            {busy ? <Loader2 size={14} className="mr-1 animate-spin" /> : null}
                            {t('references.snippetDialog.create')}
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>
        </>
    );
}
