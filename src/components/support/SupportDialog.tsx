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
    const [exportPreview, setExportPreview] = useState<{ title: string; text: string } | null>(null);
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
            setExportPreview(await r.json());
        } catch {
            /* ignore */
        }
    };

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="sm:max-w-[620px]">
                <DialogHeader>
                    <DialogTitle className="flex items-center gap-2">
                        {t('support.title')}
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <span className="inline-flex cursor-default items-center gap-1 rounded-full border border-border/60 px-2 py-0.5 text-[11px] font-normal text-muted-foreground">
                                    <ShieldCheck size={11} />
                                    {t('support.zeroPermBadge')}
                                </span>
                            </TooltipTrigger>
                            <TooltipContent side="bottom" className="max-w-72">
                                {t('support.defenseRules')}
                            </TooltipContent>
                        </Tooltip>
                    </DialogTitle>
                    <DialogDescription>{t('support.subtitle')}</DialogDescription>
                </DialogHeader>
                <div className="flex flex-col px-6 pb-6" style={{ height: 440 }}>
                    <div ref={listRef} className="min-h-0 flex-1 space-y-2 overflow-y-auto py-1">
                        {items.length === 0 && <p className="py-10 text-center text-sm text-muted-foreground">{t('support.greeting')}</p>}
                        {items.map((item, i) =>
                            item.role === 'notice' ? (
                                <div key={i} className="flex items-start gap-1.5 px-2.5 py-1 text-xs text-muted-foreground">
                                    <WifiOff size={12} className="mt-0.5 shrink-0" />
                                    <span>{item.text}</span>
                                </div>
                            ) : item.role === 'defense' ? (
                                <div
                                    key={i}
                                    className={cn(
                                        'flex items-start gap-1.5 rounded-md px-2.5 py-1.5 text-xs',
                                        item.severity === 'terminate' ? 'bg-destructive/10 text-destructive' : 'bg-amber-500/10 text-amber-600'
                                    )}
                                >
                                    <ShieldAlert size={13} className="mt-0.5 shrink-0" />
                                    <span>{item.text}</span>
                                </div>
                            ) : (
                                <div
                                    key={i}
                                    className={cn(
                                        'max-w-[85%] rounded-xl px-3 py-2 text-sm leading-relaxed',
                                        item.role === 'user' ? 'ml-auto whitespace-pre-wrap bg-primary/10' : 'support-md bg-muted/50'
                                    )}
                                >
                                    {item.role === 'assistant' ? (
                                        item.text ? (
                                            <Markdown remarkPlugins={[remarkGfm]}>{item.text}</Markdown>
                                        ) : isStreaming && i === items.length - 1 ? (
                                            '…'
                                        ) : (
                                            ''
                                        )
                                    ) : (
                                        item.text
                                    )}
                                </div>
                            )
                        )}
                    </div>
                    {terminated ? (
                        <p className="border-t pt-3 text-xs text-destructive">{t('support.terminated', { reason: terminated })}</p>
                    ) : (
                        <div className="flex items-end gap-1.5 border-t pt-3">
                            <Popover>
                                <PopoverTrigger asChild>
                                    <Button
                                        size="icon"
                                        variant="ghost"
                                        className="size-9 shrink-0 text-muted-foreground"
                                        aria-label={t('support.exportsTitle')}
                                    >
                                        <Paperclip size={15} />
                                    </Button>
                                </PopoverTrigger>
                                <PopoverContent side="top" align="start" className="w-48 p-1">
                                    <p className="px-2 py-1.5 text-[11px] text-muted-foreground">{t('support.exportsTitle')}</p>
                                    {EXPORT_KINDS.map(kind => (
                                        <button
                                            key={kind}
                                            type="button"
                                            className="w-full rounded px-2 py-1.5 text-left text-sm transition-colors hover:bg-muted"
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
                                className="max-h-28 min-h-[38px] flex-1 resize-none border-0 bg-muted/40 text-sm shadow-none focus-visible:ring-1"
                            />
                            <Button size="icon" className="size-9 shrink-0 rounded-full" onClick={send} disabled={!input.trim() || isStreaming || !sessionId}>
                                {isStreaming ? <Loader2 size={15} className="animate-spin" /> : <ArrowUp size={15} />}
                            </Button>
                        </div>
                    )}
                </div>

                {/* 出证预览: 删减确认后进入输入框 */}
                {exportPreview && (
                    <div className="absolute inset-x-6 bottom-6 top-16 z-20 flex flex-col rounded-lg border bg-popover p-3 shadow-lg">
                        <p className="text-sm font-medium">{exportPreview.title}</p>
                        <p className="mb-2 text-[11px] text-muted-foreground">{t('support.exportPreviewHint')}</p>
                        <Textarea
                            value={exportPreview.text}
                            onChange={e => setExportPreview({ ...exportPreview, text: e.target.value })}
                            className="min-h-0 flex-1 resize-none font-mono text-xs"
                        />
                        <div className="mt-2 flex justify-end gap-2">
                            <Button size="sm" variant="ghost" onClick={() => setExportPreview(null)}>
                                {t('common.cancel')}
                            </Button>
                            <Button
                                size="sm"
                                onClick={() => {
                                    setInput(prev => (prev ? `${prev}\n\n` : '') + `【${exportPreview.title}】\n${exportPreview.text}`);
                                    setExportPreview(null);
                                }}
                            >
                                {t('support.exportInsert')}
                            </Button>
                        </div>
                    </div>
                )}
            </DialogContent>
        </Dialog>
    );
}
