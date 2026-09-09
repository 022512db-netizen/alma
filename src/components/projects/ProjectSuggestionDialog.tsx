import { useEffect, useState } from 'react';
import { toast } from 'sonner';
import { Check, Folder, MessageSquare, Send, X } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import { threadBriefApiClient, type ProjectSuggestion } from '@/services';

interface Props {
    suggestion: ProjectSuggestion | null;
    open: boolean;
    onClose: () => void;
    onAccepted?: (workspaceId: string) => void;
    onDismissed?: () => void;
}

/**
 * The project draft card — the thing that makes scattered chats legible as
 * one continuing effort.
 *
 * It is a DRAFT, so the whole surface is arguable: every field is editable,
 * each contributing thread can be dropped with one click, and the bottom row
 * is a plain sentence to the AI ("这两段不是同一件事" / "重点理解偏了") which
 * rewrites the card rather than making the user do the rewriting. Nothing is
 * created until 确认.
 *
 * 关联项目 ≠ 迁移工作目录: confirming links these threads to the project and
 * creates the folder if it is missing. It never moves or copies files, which
 * is why the location line says so out loud.
 */
export function ProjectSuggestionDialog({ suggestion, open, onClose, onAccepted, onDismissed }: Props) {
    const { t } = useI18n();
    const [current, setCurrent] = useState<ProjectSuggestion | null>(suggestion);
    const [name, setName] = useState('');
    const [brief, setBrief] = useState('');
    const [focus, setFocus] = useState('');
    const [location, setLocation] = useState('');
    const [dropped, setDropped] = useState<Set<string>>(new Set());
    const [feedback, setFeedback] = useState('');
    const [revising, setRevising] = useState(false);
    const [saving, setSaving] = useState(false);

    // Re-seed the form whenever a new (or revised) draft arrives.
    useEffect(() => {
        setCurrent(suggestion);
        if (!suggestion) return;
        setName(suggestion.draft.name);
        setBrief(suggestion.draft.brief);
        setFocus(suggestion.draft.focus);
        setLocation(suggestion.draft.location);
        setDropped(new Set());
        setFeedback('');
    }, [suggestion]);

    if (!current) return null;
    const isLink = current.kind === 'link';
    const kept = current.draft.threads.filter(th => !dropped.has(th.id));

    const applyRevision = (next: ProjectSuggestion) => {
        setCurrent(next);
        setName(next.draft.name);
        setBrief(next.draft.brief);
        setFocus(next.draft.focus);
        setLocation(next.draft.location);
        setDropped(new Set());
        setFeedback('');
    };

    const handleRevise = async () => {
        const text = feedback.trim();
        if (!text || revising) return;
        setRevising(true);
        try {
            applyRevision(await threadBriefApiClient.revise(current.id, text));
        } catch (err) {
            toast.error(err instanceof Error ? err.message : String(err));
        } finally {
            setRevising(false);
        }
    };

    const handleAccept = async () => {
        if (saving) return;
        if (!kept.length) return;
        setSaving(true);
        try {
            const result = await threadBriefApiClient.accept(current.id, {
                name: name.trim(),
                brief: brief.trim(),
                focus: focus.trim(),
                location: location.trim(),
                threadIds: kept.map(th => th.id),
            });
            toast.success(t('projectSuggestion.created', { name: name.trim() }));
            onAccepted?.(result.workspaceId);
            onClose();
        } catch (err) {
            toast.error(err instanceof Error ? err.message : String(err));
        } finally {
            setSaving(false);
        }
    };

    const handleDismiss = async () => {
        try {
            await threadBriefApiClient.dismiss(current.id);
        } catch {
            /* dismissing is advisory; a failure must not trap the user here */
        }
        onDismissed?.();
        onClose();
    };

    return (
        <Dialog open={open} onOpenChange={o => !o && onClose()}>
            <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-[560px]">
                <DialogHeader>
                    <DialogTitle>{isLink ? t('projectSuggestion.linkTitle') : t('projectSuggestion.createTitle')}</DialogTitle>
                    <DialogDescription>{current.reason || t('projectSuggestion.defaultReason')}</DialogDescription>
                </DialogHeader>
                <div className="space-y-4 px-6 py-2">
                    {!isLink && (
                        <div className="space-y-1.5">
                            <label className="text-sm font-medium">{t('projectSuggestion.name')}</label>
                            <Input value={name} onChange={e => setName(e.target.value)} className="h-8" />
                        </div>
                    )}

                    <div className="space-y-1.5">
                        <label className="text-sm font-medium">{t('projectSuggestion.understanding')}</label>
                        <Textarea value={brief} onChange={e => setBrief(e.target.value)} rows={3} disabled={isLink} />
                    </div>

                    {!isLink && (
                        <div className="space-y-1.5">
                            <label className="text-sm font-medium">{t('projectSuggestion.focus')}</label>
                            <Textarea value={focus} onChange={e => setFocus(e.target.value)} rows={2} />
                        </div>
                    )}

                    <div className="space-y-1.5">
                        <label className="text-sm font-medium">{t('projectSuggestion.threads', { count: kept.length })}</label>
                        <div className="space-y-1">
                            {current.draft.threads.map(th => {
                                const off = dropped.has(th.id);
                                return (
                                    <div
                                        key={th.id}
                                        className={cn(
                                            'flex items-start gap-2 rounded-md border px-2.5 py-1.5 transition-colors',
                                            off ? 'border-dashed opacity-45' : 'border-border/70'
                                        )}
                                    >
                                        <MessageSquare size={13} className="mt-0.5 shrink-0 text-muted-foreground" />
                                        <div className="min-w-0 flex-1 text-left">
                                            <div className={cn('truncate text-xs font-medium', off && 'line-through')}>{th.title}</div>
                                            <div className="truncate text-[11px] text-muted-foreground">{th.topic}</div>
                                        </div>
                                        <button
                                            type="button"
                                            aria-label={off ? t('projectSuggestion.putBack') : t('projectSuggestion.remove')}
                                            onClick={() =>
                                                setDropped(prev => {
                                                    const next = new Set(prev);
                                                    if (next.has(th.id)) next.delete(th.id);
                                                    else next.add(th.id);
                                                    return next;
                                                })
                                            }
                                            className="mt-0.5 flex size-5 shrink-0 items-center justify-center rounded text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                                        >
                                            {off ? <Check size={12} /> : <X size={12} />}
                                        </button>
                                    </div>
                                );
                            })}
                        </div>
                    </div>

                    {current.draft.conclusions.length > 0 && (
                        <div className="space-y-1.5">
                            <label className="text-sm font-medium">{t('projectSuggestion.conclusions')}</label>
                            <ul className="space-y-0.5 text-left text-xs text-muted-foreground">
                                {current.draft.conclusions.map(c => (
                                    <li key={c}>· {c}</li>
                                ))}
                            </ul>
                        </div>
                    )}

                    <div className="space-y-1.5">
                        <label className="text-sm font-medium">{t('projectSuggestion.location')}</label>
                        <div className="flex items-center gap-2">
                            <Input value={location} onChange={e => setLocation(e.target.value)} className="h-8 flex-1 text-xs" disabled={isLink} />
                            {!isLink && (
                                <Button
                                    variant="outline"
                                    size="sm"
                                    className="gap-1"
                                    onClick={async () => {
                                        const picked = await window.selectDirectory?.();
                                        if (picked) setLocation(picked);
                                    }}
                                >
                                    <Folder size={12} /> {t('projectSuggestion.choose')}
                                </Button>
                            )}
                        </div>
                        {/* The one thing users must not have to guess about. */}
                        <div className="text-[11px] text-muted-foreground">{t('projectSuggestion.noMigration')}</div>
                    </div>

                    {/* Talk back to the card instead of rewriting it by hand. */}
                    <div className="space-y-1.5 rounded-lg border border-dashed p-3">
                        <div className="text-xs text-muted-foreground">{t('projectSuggestion.feedbackIntro')}</div>
                        <div className="flex items-center gap-2">
                            <Input
                                value={feedback}
                                onChange={e => setFeedback(e.target.value)}
                                placeholder={t('projectSuggestion.feedbackPlaceholder')}
                                className="h-8 flex-1 text-xs"
                                onKeyDown={e => e.key === 'Enter' && void handleRevise()}
                            />
                            <Button variant="outline" size="sm" className="gap-1" disabled={revising || !feedback.trim()} onClick={() => void handleRevise()}>
                                <Send size={12} /> {revising ? t('projectSuggestion.revising') : t('projectSuggestion.revise')}
                            </Button>
                        </div>
                        {current.draft.revisions?.length ? (
                            <div className="space-y-0.5 pt-1 text-left text-[11px] italic text-muted-foreground">
                                {current.draft.revisions.map(r => (
                                    <div key={r.at} className="truncate">
                                        “{r.feedback}”
                                    </div>
                                ))}
                            </div>
                        ) : null}
                    </div>
                </div>
                <DialogFooter>
                    <Button variant="ghost" size="sm" onClick={() => void handleDismiss()}>
                        {t('projectSuggestion.notNow')}
                    </Button>
                    <Button size="sm" className="gap-1" disabled={saving || !kept.length || (!isLink && !name.trim())} onClick={() => void handleAccept()}>
                        <Check size={13} /> {isLink ? t('projectSuggestion.confirmLink') : t('projectSuggestion.confirmCreate')}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}
