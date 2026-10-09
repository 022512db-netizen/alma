import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useSetAtom } from 'jotai';
import { AtSign, Languages, Loader2, MessageSquareQuote, Paperclip, Quote } from 'lucide-react';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { useI18n, useSettings } from '@/hooks';
import { referencesApiClient } from '@/services';
import { makeComposerSend, makeReferenceInsert, pendingComposerSendAtom, pendingReferenceInsertAtom } from '@/atoms/references';
import { sanitizeReferenceLabel } from '@/lib/references/core';
import { normalizeSelectionActions, quickAskMessage } from '@/lib/references/selectionActions';
import { useAddScratchReference } from './scratchReferences';
import { offersTranslation, useInlineTranslate } from '@/hooks/useInlineTranslate';

interface SelectionState {
    text: string;
    messageId: string | null;
    sourceThreadId: string | null;
    left: number;
    top: number;
    translatable: boolean;
}

const MIN_SELECTION_CHARS = 3;
const MAX_SELECTION_CHARS = 20000;
/** Keeps a floating pill this far from the window's edges. */
const EDGE_MARGIN = 8;

/**
 * The left edge that centers a pill of `width` over `anchor` while keeping it
 * whole inside the window. Positioning by `left` + `translateX(-50%)` instead
 * let the browser shrink the pill to the room left of the window's right edge,
 * so near the edge its labels wrapped one character per line (Discord report).
 */
function pillLeft(anchor: number, width: number): number {
    const max = window.innerWidth - EDGE_MARGIN - width;
    return Math.max(EDGE_MARGIN, Math.min(anchor - width / 2, max));
}

interface SelectionSource {
    /** The message the passage came from, when it can be told. */
    messageId: string | null;
    /** The thread it came from when that is not the one in view (the @ page reading another thread). */
    threadId: string | null;
    /** The element that bounds the source: a selection must start and end inside the same one. */
    root: HTMLElement;
}

/**
 * Where a selection point sits: inside a chat message (`data-message-id`), or
 * inside a surface that opts in with `data-selection-source` — the dock's @
 * page, whose thread turns name their own thread and message with
 * `data-selection-thread-id` / `data-selection-message-id` (not
 * `data-message-id`: lookups of the chat's own rows must not find them).
 */
function findSelectionSource(node: Node | null): SelectionSource | null {
    let el: HTMLElement | null = node instanceof HTMLElement ? node : (node?.parentElement ?? null);
    let turn: HTMLElement | null = null;
    while (el) {
        const id = el.getAttribute('data-message-id');
        if (id) return { messageId: id, threadId: null, root: el };
        if (!turn && el.hasAttribute('data-selection-message-id')) turn = el;
        if (el.hasAttribute('data-selection-source')) {
            return turn
                ? { messageId: turn.getAttribute('data-selection-message-id'), threadId: turn.getAttribute('data-selection-thread-id'), root: turn }
                : { messageId: null, threadId: null, root: el };
        }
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
    const setPendingSend = useSetAtom(pendingComposerSendAtom);
    const buttonRef = useRef<HTMLButtonElement>(null);
    const inputRef = useRef<HTMLInputElement>(null);
    const addScratch = useAddScratchReference();
    const { translateRange } = useInlineTranslate();
    // Where the toolbar stood when 「翻译」 was clicked: a quiet pill waits there
    // while the tool model works, so a slow answer does not look like a dead click.
    const [translating, setTranslating] = useState<{ left: number; top: number } | null>(null);
    // Measured before paint, so the toolbar first draws already inside the window.
    const toolbarRef = useRef<HTMLDivElement>(null);
    const [toolbarWidth, setToolbarWidth] = useState(0);
    const statusRef = useRef<HTMLDivElement>(null);
    const [statusWidth, setStatusWidth] = useState(0);
    useLayoutEffect(() => {
        setToolbarWidth(toolbarRef.current?.offsetWidth ?? 0);
    }, [state, actions.length]);
    useLayoutEffect(() => {
        setStatusWidth(statusRef.current?.offsetWidth ?? 0);
    }, [translating]);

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
            const start = findSelectionSource(range.startContainer);
            const end = findSelectionSource(range.endContainer);
            if (!start || !end || start.root !== end.root) {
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
            setState({
                text,
                messageId: start.messageId,
                sourceThreadId: start.threadId,
                left: rect.left + rect.width / 2,
                top: rect.top,
                translatable: offersTranslation(text, range),
            });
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
                threadId: pendingSelection.sourceThreadId ?? threadId,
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

    // A custom action is a one-off question: the prompt goes out with the
    // selection quoted under it, and nothing is captured — a snippet object
    // per quick ask would pile up in the reference store and the @ inspector
    // for text the person only wanted explained (Discord report).
    const handleAction = useCallback(
        (prompt: string) => {
            if (!state || !threadId) return;
            const selection = state;
            setState(null);
            window.getSelection()?.removeAllRanges();
            setPendingSend(makeComposerSend(quickAskMessage(prompt, selection.text)));
        },
        [state, threadId, setPendingSend]
    );

    // 「加入参考」: the passage goes on the table for this discussion — no name
    // to type, no snippet object left behind; the tray forgets it in 30 min.
    const handleScratch = useCallback(() => {
        if (!state || !threadId) return;
        const selection = state;
        setState(null);
        window.getSelection()?.removeAllRanges();
        void addScratch({ kind: 'text', payload: { text: selection.text }, threadId });
    }, [state, threadId, addScratch]);

    // 「翻译」: the passage is rewritten in the UI language where it stands, and
    // reads that way until clicked. Offered only when its script differs from
    // the UI language's, so text the person already reads is not cluttered.
    const handleTranslate = useCallback(() => {
        if (!state) return;
        const selection = window.getSelection();
        if (!selection || selection.rangeCount === 0) return;
        const range = selection.getRangeAt(0).cloneRange();
        const at = { left: state.left, top: state.top };
        setState(null);
        selection.removeAllRanges();
        setTranslating(at);
        void translateRange(range).finally(() => setTranslating(null));
    }, [state, translateRange]);

    const top = state ? Math.max(8, state.top - 36) : 0;
    const left = state ? pillLeft(state.left, toolbarWidth) : 0;

    return (
        <>
            {/* On body, not in the chat column: that column is its own z-10
                stacking context and the dock beside it is another, so a toolbar
                over a selection in the dock's @ page drew but took no clicks. */}
            {state
                ? createPortal(
                      <div
                          ref={toolbarRef}
                          role="toolbar"
                          onMouseDown={e => e.preventDefault()}
                          // no-drag: a selection near the top of the chat puts the
                          // toolbar over the title bar's drag region, which swallowed
                          // every click on it (Discord: Margma).
                          style={
                              {
                                  position: 'fixed',
                                  top,
                                  left,
                                  zIndex: 60,
                                  maxWidth: `calc(100vw - ${2 * EDGE_MARGIN}px)`,
                                  WebkitAppRegion: 'no-drag',
                              } as React.CSSProperties
                          }
                          // A window narrower than the actions wraps them onto a second row whole.
                          className="flex w-max flex-wrap items-stretch [&>*]:whitespace-nowrap divide-x divide-border rounded-md border border-border bg-popover text-xs font-medium text-popover-foreground shadow-md"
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
                          <button
                              type="button"
                              onClick={handleScratch}
                              className="flex items-center gap-1.5 px-2 py-1 transition-colors last:rounded-r-md hover:bg-muted"
                              aria-label={t('references.scratch.add')}
                          >
                              <Paperclip size={12} />
                              {t('references.scratch.add')}
                          </button>
                          {state.translatable && (
                              <button
                                  type="button"
                                  onClick={handleTranslate}
                                  className="flex items-center gap-1.5 px-2 py-1 transition-colors last:rounded-r-md hover:bg-muted"
                                  aria-label={t('translate.action')}
                              >
                                  <Languages size={12} />
                                  {t('translate.action')}
                              </button>
                          )}
                          {actions.map(action => (
                              <button
                                  key={action.label}
                                  type="button"
                                  onClick={() => handleAction(action.prompt)}
                                  className="flex items-center gap-1.5 px-2 py-1 transition-colors last:rounded-r-md hover:bg-muted"
                              >
                                  <MessageSquareQuote size={12} />
                                  {action.label}
                              </button>
                          ))}
                      </div>,
                      document.body
                  )
                : null}
            {translating
                ? createPortal(
                      <div
                          ref={statusRef}
                          role="status"
                          style={{
                              position: 'fixed',
                              top: Math.max(8, translating.top - 36),
                              left: pillLeft(translating.left, statusWidth),
                              zIndex: 60,
                          }}
                          className="flex w-max items-center whitespace-nowrap gap-1.5 rounded-md border border-border bg-popover px-2 py-1 text-xs text-muted-foreground shadow-md"
                      >
                          <Loader2 size={12} className="animate-spin" />
                          {t('translate.busy')}
                      </div>,
                      document.body
                  )
                : null}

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
