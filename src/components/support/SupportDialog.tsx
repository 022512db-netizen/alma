import { useCallback, useEffect, useRef, useState } from 'react';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Textarea } from '@/components/ui/textarea';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { ShieldCheck, ShieldAlert, ArrowUp, Loader2, Paperclip, WifiOff } from 'lucide-react';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { remarkCjkStrong } from './cjkStrongFallback';
import { GFM_OPTIONS } from '@/lib/markdownGfm';

let cachedBase: string | null = null;
async function apiBase(): Promise<string> {
    if (cachedBase) return cachedBase;
    try {
        const info = await window.apiServer?.getInfo();
        if (info?.baseURL) cachedBase = info.baseURL;
    } catch {
        /* fall through */
    }
    if (!cachedBase) cachedBase = `http://localhost:${import.meta.env.VITE_API_PORT || 23001}`;
    return cachedBase;
}

interface DefenseFlag {
    severity: 'warn' | 'terminate';
    rule: string;
    reason: string;
}

interface ChatItem {
    role: 'user' | 'assistant' | 'defense' | 'notice';
    text: string;
    severity?: 'warn' | 'terminate';
}

const EXPORT_KINDS = ['version', 'errors', 'tasks', 'rearview'] as const;

/**
 * 零权限官方客服。Quiet-until-it-matters: 平时只是一个干净的对话窗; 防御层
 * 的存在感只有标题旁一枚盾徽(说明进 tooltip), 出事时以行内横幅现身并切断
 * 会话。防御规则在主进程(确定性代码), 对话内容改变不了它。
 */
export function SupportDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
    const { t } = useI18n();
    const [sessionId, setSessionId] = useState<string | null>(null);
    const [items, setItems] = useState<ChatItem[]>([]);
    const [input, setInput] = useState('');
    const [isStreaming, setIsStreaming] = useState(false);
    const [terminated, setTerminated] = useState<string | null>(null);
    const [exportPreview, setExportPreview] = useState<{ kind: (typeof EXPORT_KINDS)[number]; text: string } | null>(null);
    const listRef = useRef<HTMLDivElement>(null);

    useEffect(() => {
        if (!open) return;
        setItems([]);
        setTerminated(null);
        setExportPreview(null);
        apiBase()
            .then(base => fetch(`${base}/api/support/session`, { method: 'POST' }))
            .then(r => r.json())
            .then(d => setSessionId(d.id))
            .catch(() => setSessionId(null));
        return () => {
            // Ephemeral by construction: closing the window destroys the session.
            setSessionId(prev => {
                if (prev)
                    apiBase()
                        .then(base => fetch(`${base}/api/support/session/${prev}`, { method: 'DELETE' }))
                        .catch(() => {});
                return null;
            });
        };
    }, [open]);

    useEffect(() => {
        listRef.current?.scrollTo({ top: listRef.current.scrollHeight });
    }, [items]);

    const send = useCallback(async () => {
        const text = input.trim();
        if (!text || !sessionId || isStreaming || terminated) return;
        setInput('');
        setItems(prev => [...prev, { role: 'user', text }]);
        setIsStreaming(true);
        try {
            const resp = await fetch(`${await apiBase()}/api/support/session/${sessionId}/message`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ text }),
            });
            if (resp.status === 422) {
                const data = await resp.json();
                const flags: DefenseFlag[] = data.flags ?? [];
                setItems(prev => [...prev.slice(0, -1), { role: 'defense', text: flags.map(f => f.reason).join('；'), severity: 'terminate' }]);
                setInput(text);
                return;
            }
            if (!resp.ok || !resp.body) {
                const data = await resp.json().catch(() => ({}));
                setItems(prev => [...prev, { role: 'defense', text: data.error || `HTTP ${resp.status}`, severity: 'warn' }]);
                return;
            }
            setItems(prev => [...prev, { role: 'assistant', text: '' }]);
            const reader = resp.body.getReader();
            const decoder = new TextDecoder();
            let buffer = '';
            for (;;) {
                const { done, value } = await reader.read();
                if (done) break;
                buffer += decoder.decode(value, { stream: true });
                const events = buffer.split('\n\n');
                buffer = events.pop() ?? '';
                for (const raw of events) {
                    const line = raw.split('\n').find(l => l.startsWith('data: '));
                    if (!line) continue;
                    let event: { type: string; text?: string; flags?: DefenseFlag[]; terminated?: string | null; message?: string; reason?: string };
                    try {
                        event = JSON.parse(line.slice(6));
                    } catch {
                        continue;
                    }
                    if (event.type === 'mode') {
                        // Offline triage took over this turn (no model / model died
                        // before speaking). One quiet notice per session is enough.
                        const noticeText = t(event.reason === 'model_failed' ? 'support.offlineModelFailed' : 'support.offlineNoModel');
                        setItems(prev => {
                            if (prev.some(it => it.role === 'notice' && it.text === noticeText)) return prev;
                            // The empty assistant bubble is already appended; slot the
                            // notice in front of it so it reads as a preface.
                            const next = [...prev];
                            const at = next.length && next[next.length - 1].role === 'assistant' && !next[next.length - 1].text ? next.length - 1 : next.length;
                            next.splice(at, 0, { role: 'notice', text: noticeText });
                            return next;
                        });
                    } else if (event.type === 'delta' && event.text) {
                        setItems(prev => {
                            const next = [...prev];
                            const last = next[next.length - 1];
                            if (last?.role === 'assistant') next[next.length - 1] = { ...last, text: last.text + event.text };
                            return next;
                        });
                    } else if (event.type === 'flags' && event.flags) {
                        for (const f of event.flags) {
                            setItems(prev => [...prev, { role: 'defense', text: f.reason, severity: f.severity }]);
                        }
                    } else if (event.type === 'done') {
                        if (event.terminated) setTerminated(event.terminated);
                    } else if (event.type === 'error') {
                        setItems(prev => [...prev, { role: 'defense', text: event.message || 'error', severity: 'warn' }]);
                    }
                }
            }
        } finally {
            setIsStreaming(false);
        }
    }, [input, sessionId, isStreaming, terminated, t]);

    const loadExport = async (kind: (typeof EXPORT_KINDS)[number]) => {
        try {
            const r = await fetch(`${await apiBase()}/api/support/exports/${kind}`);
            // The endpoint ships its own zh title; the panel titles it in the UI's language.
            setExportPreview({ kind, text: (await r.json()).text });
        } catch {
            /* ignore */
        }
    };

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="sm:max-w-[600px]">
                <DialogHeader className="pb-2">
                    <DialogTitle className="flex items-center gap-2">
                        {t('support.title')}
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <span className="inline-flex cursor-default items-center gap-1 rounded-full border border-border/50 px-2 py-0.5 text-[10px] font-normal uppercase tracking-wide text-muted-foreground">
                                    <ShieldCheck size={10} />
                                    {t('support.zeroPermBadge')}
                                </span>
                            </TooltipTrigger>
                            <TooltipContent side="bottom" className="max-w-72">
                                {t('support.defenseRules')}
                            </TooltipContent>
                        </Tooltip>
                    </DialogTitle>
                    <DialogDescription className="text-xs">{t('support.subtitle')}</DialogDescription>
                </DialogHeader>
                <div className="flex flex-col px-6 pb-6">
                    {exportPreview ? (
                        /* 出证预览: 删减确认后进入输入框。占据整个正文而不是浮在上面 —— 浮层
                           在一个高度跟着对话走的面板里只会被挤扁。 */
                        <div className="flex flex-col">
                            <p className="text-sm font-medium">{t(`support.export_${exportPreview.kind}`)}</p>
                            <p className="mb-2 text-[11px] leading-relaxed text-muted-foreground">{t('support.exportPreviewHint')}</p>
                            <Textarea
                                value={exportPreview.text}
                                onChange={e => setExportPreview({ ...exportPreview, text: e.target.value })}
                                className="max-h-[min(46vh,380px)] min-h-24 resize-none overflow-y-auto rounded-lg font-mono text-xs leading-relaxed"
                            />
                            <div className="mt-3 flex justify-end gap-2">
                                <Button size="sm" variant="ghost" onClick={() => setExportPreview(null)}>
                                    {t('common.cancel')}
                                </Button>
                                <Button
                                    size="sm"
                                    onClick={() => {
                                        setInput(
                                            prev => (prev ? `${prev}\n\n` : '') + `【${t(`support.export_${exportPreview.kind}`)}】\n${exportPreview.text}`
                                        );
                                        setExportPreview(null);
                                    }}
                                >
                                    {t('support.exportInsert')}
                                </Button>
                            </div>
                        </div>
                    ) : (
                        <>
                            {/* The panel follows the conversation up to a cap, instead of a fixed pane
                       with a permanent void above the first message. */}
                            <div ref={listRef} className="-mx-2 max-h-[min(52vh,420px)] overflow-y-auto px-2">
                                {items.length === 0 ? (
                                    <div className="flex min-h-[168px] flex-col items-center justify-center gap-2.5 text-center">
                                        <ShieldCheck size={18} className="text-muted-foreground/40" />
                                        <p className="max-w-[42ch] text-xs leading-relaxed text-muted-foreground">{t('support.greeting')}</p>
                                    </div>
                                ) : (
                                    <div className="flex flex-col gap-3 py-2">
                                        {items.map((item, i) =>
                                            item.role === 'notice' ? (
                                                <div key={i} className="flex items-start gap-1.5 text-[11px] leading-relaxed text-muted-foreground">
                                                    <WifiOff size={11} className="mt-[3px] shrink-0" />
                                                    <span>{item.text}</span>
                                                </div>
                                            ) : item.role === 'defense' ? (
                                                <div
                                                    key={i}
                                                    className={cn(
                                                        'flex items-start gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs leading-relaxed',
                                                        item.severity === 'terminate'
                                                            ? 'border-destructive/25 bg-destructive/5 text-destructive'
                                                            : 'border-amber-500/25 bg-amber-500/5 text-amber-600 dark:text-amber-400'
                                                    )}
                                                >
                                                    <ShieldAlert size={13} className="mt-[2px] shrink-0" />
                                                    <span>{item.text}</span>
                                                </div>
                                            ) : item.role === 'user' ? (
                                                /* w-fit, or `ml-auto` still paints an 85%-wide slab behind a two-letter message. */
                                                <div
                                                    key={i}
                                                    className="ml-auto w-fit max-w-[85%] whitespace-pre-wrap rounded-2xl rounded-br-md bg-muted px-3.5 py-2 text-sm leading-relaxed"
                                                >
                                                    {item.text}
                                                </div>
                                            ) : (
                                                /* The assistant answers in prose, not in a bubble: a support reply is
                                           usually a list of steps, and a tinted box around it reads as a wall. */
                                                <div key={i} className="support-md text-sm leading-relaxed text-foreground/90">
                                                    {item.text ? (
                                                        <Markdown remarkPlugins={[[remarkGfm, GFM_OPTIONS], remarkCjkStrong]}>{item.text}</Markdown>
                                                    ) : isStreaming && i === items.length - 1 ? (
                                                        <span className="inline-block size-1.5 animate-pulse rounded-full bg-muted-foreground/60 align-middle" />
                                                    ) : null}
                                                </div>
                                            )
                                        )}
                                    </div>
                                )}
                            </div>
                            {terminated ? (
                                <p className="mt-3 flex items-start gap-1.5 rounded-lg border border-destructive/25 bg-destructive/5 px-2.5 py-2 text-xs text-destructive">
                                    <ShieldAlert size={13} className="mt-[2px] shrink-0" />
                                    <span>{t('support.terminated', { reason: terminated })}</span>
                                </p>
                            ) : (
                                <div className="mt-3 flex items-end gap-1 rounded-2xl border border-border/60 bg-muted/25 p-1.5 transition-colors focus-within:border-border focus-within:bg-muted/40">
                                    <Popover>
                                        <PopoverTrigger asChild>
                                            <Button
                                                size="icon-sm"
                                                variant="ghost"
                                                className="rounded-full! text-muted-foreground/70 hover:text-foreground"
                                                aria-label={t('support.exportsTitle')}
                                            >
                                                <Paperclip size={15} />
                                            </Button>
                                        </PopoverTrigger>
                                        <PopoverContent side="top" align="start" className="w-52 p-1">
                                            <p className="px-2 py-1.5 text-[11px] text-muted-foreground">{t('support.exportsTitle')}</p>
                                            {EXPORT_KINDS.map(kind => (
                                                <button
                                                    key={kind}
                                                    type="button"
                                                    className="w-full rounded-md px-2 py-1.5 text-left text-sm transition-colors hover:bg-muted"
                                                    onClick={() => loadExport(kind)}
                                                >
                                                    {t(`support.export_${kind}`)}
                                                </button>
                                            ))}
                                        </PopoverContent>
                                    </Popover>
                                    <Textarea
                                        value={input}
                                        onChange={e => setInput(e.target.value)}
                                        onKeyDown={e => {
                                            if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing && e.keyCode !== 229) {
                                                e.preventDefault();
                                                send();
                                            }
                                        }}
                                        placeholder={t('support.inputPlaceholder')}
                                        className="max-h-28 min-h-8! flex-1 resize-none border-0 bg-transparent px-1.5! py-1.5! text-sm shadow-none focus-visible:ring-0 dark:bg-transparent"
                                    />
                                    <Button size="icon-sm" className="rounded-full!" onClick={send} disabled={!input.trim() || isStreaming || !sessionId}>
                                        {isStreaming ? <Loader2 size={15} className="animate-spin" /> : <ArrowUp size={15} />}
                                    </Button>
                                </div>
                            )}
                        </>
                    )}
                </div>
            </DialogContent>
        </Dialog>
    );
}
