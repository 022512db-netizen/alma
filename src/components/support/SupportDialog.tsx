import { useCallback, useEffect, useRef, useState } from 'react';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Textarea } from '@/components/ui/textarea';
import { ShieldCheck, ShieldAlert, Send, Loader2, PhoneOff, FileDown } from 'lucide-react';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';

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
    role: 'user' | 'assistant' | 'defense';
    text: string;
    severity?: 'warn' | 'terminate';
}

const EXPORT_KINDS = ['version', 'errors', 'tasks', 'rearview'] as const;

/**
 * 零权限官方客服窗口：左侧客服对话，右侧本机防御窗格。
 * 防御规则在主进程（确定性代码），此组件只是它的可视化 —— 客服内容
 * 无法修改防御行为。出证内容必须经预览删减确认后才进入输入框。
 */
export function SupportDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
    const { t } = useI18n();
    const [sessionId, setSessionId] = useState<string | null>(null);
    const [items, setItems] = useState<ChatItem[]>([]);
    const [defenseLog, setDefenseLog] = useState<DefenseFlag[]>([]);
    const [input, setInput] = useState('');
    const [isStreaming, setIsStreaming] = useState(false);
    const [terminated, setTerminated] = useState<string | null>(null);
    const [exportPreview, setExportPreview] = useState<{ title: string; text: string } | null>(null);
    const listRef = useRef<HTMLDivElement>(null);

    useEffect(() => {
        if (!open) return;
        setItems([]);
        setDefenseLog([]);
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
                setDefenseLog(prev => [...prev, ...flags]);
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
                    let event: { type: string; text?: string; flags?: DefenseFlag[]; terminated?: string | null; message?: string };
                    try {
                        event = JSON.parse(line.slice(6));
                    } catch {
                        continue;
                    }
                    if (event.type === 'delta' && event.text) {
                        setItems(prev => {
                            const next = [...prev];
                            const last = next[next.length - 1];
                            if (last?.role === 'assistant') next[next.length - 1] = { ...last, text: last.text + event.text };
                            return next;
                        });
                    } else if (event.type === 'flags' && event.flags) {
                        setDefenseLog(prev => [...prev, ...event.flags!]);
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
    }, [input, sessionId, isStreaming, terminated]);

    const loadExport = async (kind: (typeof EXPORT_KINDS)[number]) => {
        try {
            const r = await fetch(`${await apiBase()}/api/support/exports/${kind}`);
            setExportPreview(await r.json());
        } catch {
            /* ignore */
        }
    };

    const killSession = () => {
        if (sessionId)
            apiBase()
                .then(base => fetch(`${base}/api/support/session/${sessionId}`, { method: 'DELETE' }))
                .catch(() => {});
        setTerminated(t('support.killedByUser'));
    };

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="sm:max-w-[860px]">
                <DialogHeader>
                    <DialogTitle className="flex items-center gap-2">
                        <ShieldCheck size={17} className="text-emerald-600" />
                        {t('support.title')}
                    </DialogTitle>
                    <DialogDescription>{t('support.subtitle')}</DialogDescription>
                </DialogHeader>
                <div className="grid grid-cols-[1fr_260px] gap-3 px-6 pb-6" style={{ height: 480 }}>
                    {/* 客服窗格 */}
                    <div className="flex min-h-0 flex-col rounded-lg border">
                        <div ref={listRef} className="min-h-0 flex-1 space-y-2 overflow-y-auto p-3">
                            {items.length === 0 && <p className="py-8 text-center text-sm text-muted-foreground">{t('support.greeting')}</p>}
                            {items.map((item, i) =>
                                item.role === 'defense' ? (
                                    <div
                                        key={i}
                                        className={cn(
                                            'flex items-start gap-1.5 rounded-md border px-2.5 py-1.5 text-xs',
                                            item.severity === 'terminate'
                                                ? 'border-destructive/50 bg-destructive/10 text-destructive'
                                                : 'border-amber-400/50 bg-amber-50/60 text-amber-700 dark:bg-amber-950/30'
                                        )}
                                    >
                                        <ShieldAlert size={13} className="mt-0.5 shrink-0" />
                                        <span>{item.text}</span>
                                    </div>
                                ) : (
                                    <div
                                        key={i}
                                        className={cn(
                                            'max-w-[85%] whitespace-pre-wrap rounded-lg px-3 py-2 text-sm',
                                            item.role === 'user' ? 'ml-auto bg-primary/10' : 'bg-muted/60'
                                        )}
                                    >
                                        {item.text || (isStreaming && i === items.length - 1 ? '…' : '')}
                                    </div>
                                )
                            )}
                        </div>
                        {terminated ? (
                            <div className="border-t bg-destructive/10 px-3 py-2 text-xs text-destructive">
                                {t('support.terminated', { reason: terminated })}
                            </div>
                        ) : (
                            <div className="flex items-end gap-2 border-t p-2">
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
                                    className="max-h-28 min-h-[38px] flex-1 resize-none text-sm"
                                />
                                <Button size="icon" className="size-9 shrink-0" onClick={send} disabled={!input.trim() || isStreaming || !sessionId}>
                                    {isStreaming ? <Loader2 size={15} className="animate-spin" /> : <Send size={15} />}
                                </Button>
                            </div>
                        )}
                    </div>

                    {/* 本机防御窗格 */}
                    <div className="flex min-h-0 flex-col gap-2">
                        <div className="rounded-lg border border-emerald-500/30 bg-emerald-50/40 p-2.5 text-[11px] leading-relaxed text-emerald-800 dark:bg-emerald-950/20 dark:text-emerald-300">
                            <p className="mb-1 flex items-center gap-1 font-medium">
                                <ShieldCheck size={12} />
                                {t('support.defenseTitle')}
                            </p>
                            {t('support.defenseRules')}
                        </div>
                        <div className="space-y-1">
                            <p className="text-[11px] font-medium text-muted-foreground">{t('support.exportsTitle')}</p>
                            {EXPORT_KINDS.map(kind => (
                                <Button key={kind} size="sm" variant="outline" className="h-7 w-full justify-start text-xs" onClick={() => loadExport(kind)}>
                                    <FileDown size={12} className="mr-1.5" />
                                    {t(`support.export_${kind}`)}
                                </Button>
                            ))}
                        </div>
                        <div className="min-h-0 flex-1 overflow-y-auto rounded-md border p-2">
                            <p className="mb-1 text-[11px] font-medium text-muted-foreground">{t('support.defenseLog')}</p>
                            {defenseLog.length === 0 ? (
                                <p className="text-[11px] text-muted-foreground/60">{t('support.defenseLogEmpty')}</p>
                            ) : (
                                defenseLog.map((f, i) => (
                                    <p key={i} className={cn('mb-1 text-[11px]', f.severity === 'terminate' ? 'text-destructive' : 'text-amber-600')}>
                                        [{f.rule}] {f.reason}
                                    </p>
                                ))
                            )}
                        </div>
                        <Button
                            size="sm"
                            variant="outline"
                            className="h-8 w-full border-destructive/60 text-destructive hover:bg-destructive hover:text-white"
                            onClick={killSession}
                            disabled={!!terminated}
                        >
                            <PhoneOff size={13} className="mr-1.5" />
                            {t('support.kill')}
                        </Button>
                    </div>
                </div>

                {/* 出证预览：用户删减确认后进入输入框 */}
                {exportPreview && (
                    <div className="absolute inset-x-6 bottom-6 top-20 z-20 flex flex-col rounded-lg border bg-popover p-3 shadow-xl">
                        <p className="mb-1 text-sm font-medium">{exportPreview.title}</p>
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
