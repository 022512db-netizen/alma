import { memo, useCallback, useEffect, useMemo, useState } from 'react';
import i18n from '@/lib/i18n';
import { ShieldAlert } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { usePendingToolApprovalsByThread } from '@/hooks';
import type { PendingToolApproval } from '@/hooks/usePendingToolApprovals';
import type { ChatMessage } from '@/services';

function canonicalizeToolCallId(toolCallId: string): string {
    return toolCallId.replace(/_dup_\d+$/, '');
}

function getToolCallIdsFromMessages(messages: ChatMessage[]): Set<string> {
    const ids = new Set<string>();
    for (const msg of messages) {
        const parts = msg.message.parts;
        if (!parts) continue;
        for (const part of parts) {
            if (part && typeof part === 'object' && 'toolCallId' in part) {
                const id = (part as { toolCallId?: string }).toolCallId;
                if (typeof id === 'string') {
                    ids.add(id);
                    ids.add(canonicalizeToolCallId(id));
                }
            }
        }
    }
    return ids;
}

function getApprovalToolCallId(approval: PendingToolApproval): string | undefined {
    const toolCallId = approval.metadata?.toolCallId;
    return typeof toolCallId === 'string' && toolCallId.trim() ? toolCallId : undefined;
}

interface ApprovalCardProps {
    approval: PendingToolApproval;
}

const ApprovalCard = memo(function ApprovalCard({ approval }: ApprovalCardProps) {
    const isDanger = approval.type === 'danger';
    const [isResponding, setIsResponding] = useState(false);
    const [showDenyReasonInput, setShowDenyReasonInput] = useState(false);
    const [denyReason, setDenyReason] = useState('');

    useEffect(() => {
        setShowDenyReasonInput(false);
        setDenyReason('');
    }, [approval.requestId]);

    const respond = useCallback(
        async (response: { action: 'allow_once' | 'allow_always' | 'deny' | 'deny_with_reason'; reason?: string }) => {
            if (isResponding) return;
            setIsResponding(true);
            try {
                await window.toolApprovalDialog?.respond(approval.requestId, response);
            } catch (error) {
                console.error('[PendingApprovalCard] Failed to respond:', error);
            } finally {
                setIsResponding(false);
            }
        },
        [approval.requestId, isResponding]
    );

    return (
        <div
            className={cn(
                'max-w-xl min-w-[300px] rounded-xl border px-3.5 py-3 backdrop-blur-[1px] shadow-[0_2px_6px_rgba(15,23,42,0.08),0_6px_18px_rgba(15,23,42,0.06),inset_0_1px_0_rgba(255,255,255,0.05)]',
                isDanger
                    ? 'border-destructive/35 bg-gradient-to-br from-destructive/[0.085] via-background/96 to-background/90'
                    : 'border-border/75 bg-gradient-to-br from-background/96 via-background/92 to-muted/35'
            )}
        >
            <div className="flex items-start gap-2">
                <div
                    className={cn(
                        'mt-0.5 flex size-6 shrink-0 items-center justify-center rounded-md border',
                        isDanger ? 'border-destructive/35 bg-destructive/12 text-destructive' : 'border-primary/30 bg-primary/12 text-primary'
                    )}
                >
                    <ShieldAlert className="size-3.5" />
                </div>
                <div className="min-w-0 flex-1">
                    <div className="text-[11px] font-medium uppercase tracking-[0.12em] text-muted-foreground/80">{i18n.t('chat.permissionRequest')}</div>
                    <div className="mt-0.5 text-sm font-semibold leading-tight">{approval.title || i18n.t('chat.toolPermission.toolPermissionRequired')}</div>
                    <pre className="mt-2 max-h-36 overflow-y-auto whitespace-pre-wrap break-words rounded-lg border border-border/60 bg-background/45 px-2.5 py-2 text-[12px] leading-relaxed text-foreground/85">
                        {approval.message}
                    </pre>
                    {showDenyReasonInput && (
                        <input
                            type="text"
                            value={denyReason}
                            onChange={event => setDenyReason(event.target.value)}
                            placeholder={i18n.t('chat.denialReasonPlaceholder')}
                            className={cn(
                                'mt-2 h-9 w-full rounded-lg border bg-background/70 px-3 text-xs text-foreground placeholder:text-muted-foreground/70',
                                'focus-visible:outline-none focus-visible:ring-2',
                                isDanger ? 'border-destructive/35 focus-visible:ring-destructive/35' : 'border-primary/30 focus-visible:ring-primary/30'
                            )}
                            disabled={isResponding}
                        />
                    )}
                    <div className="mt-2.5 flex flex-wrap justify-end gap-2">
                        <Button
                            size="sm"
                            variant="outline"
                            disabled={isResponding}
                            className="h-9 rounded-lg border-destructive/35 bg-background/55 px-4 text-sm font-semibold text-destructive shadow-[0_1px_3px_rgba(15,23,42,0.08),0_3px_8px_rgba(15,23,42,0.05),inset_0_1px_0_rgba(255,255,255,0.04)] hover:border-destructive/55 hover:bg-destructive/12"
                            onClick={() => void respond({ action: 'deny' })}
                        >
                            {approval.cancelLabel || i18n.t('chat.toolPermission.deny')}
                        </Button>
                        <Button
                            size="sm"
                            variant="outline"
                            disabled={isResponding || (showDenyReasonInput && !denyReason.trim())}
                            className={cn(
                                'h-9 rounded-lg px-4 text-sm font-semibold shadow-[0_1px_3px_rgba(15,23,42,0.08),0_3px_8px_rgba(15,23,42,0.05),inset_0_1px_0_rgba(255,255,255,0.04)]',
                                showDenyReasonInput
                                    ? 'border-primary/35 bg-primary/12 text-primary hover:bg-primary/18'
                                    : 'border-border/75 bg-background/55 text-foreground/85 hover:bg-muted/65'
                            )}
                            onClick={() => {
                                if (!showDenyReasonInput) {
                                    setShowDenyReasonInput(true);
                                    return;
                                }
                                const trimmedReason = denyReason.trim();
                                if (!trimmedReason) return;
                                void respond({ action: 'deny_with_reason', reason: trimmedReason });
                            }}
                        >
                            {showDenyReasonInput ? i18n.t('chat.toolPermission.submitDenyReason') : i18n.t('chat.toolPermission.denyWithReason')}
                        </Button>
                        <Button
                            size="sm"
                            variant={isDanger ? 'destructive' : 'default'}
                            disabled={isResponding}
                            className="h-9 rounded-lg px-4 text-sm font-semibold shadow-[0_1px_3px_rgba(15,23,42,0.12),0_3px_8px_rgba(15,23,42,0.08),inset_0_1px_0_rgba(255,255,255,0.06)]"
                            onClick={() => void respond({ action: 'allow_once' })}
                        >
                            {approval.confirmLabel || i18n.t('chat.toolPermission.allow')}
                        </Button>
                        <Button
                            size="sm"
                            variant="outline"
                            disabled={isResponding}
                            className="h-9 rounded-lg border-primary/35 bg-primary/12 px-4 text-sm font-semibold text-primary shadow-[0_1px_3px_rgba(15,23,42,0.08),0_3px_8px_rgba(15,23,42,0.05),inset_0_1px_0_rgba(255,255,255,0.04)] hover:bg-primary/20"
                            onClick={() => void respond({ action: 'allow_always' })}
                        >
                            {i18n.t('chat.toolPermission.alwaysAllow')}
                        </Button>
                    </div>
                </div>
            </div>
        </div>
    );
});

interface PendingApprovalCardsProps {
    threadId: string;
    messages: ChatMessage[];
}

export const PendingApprovalCards = memo(function PendingApprovalCards({ threadId, messages }: PendingApprovalCardsProps) {
    const pendingByThread = usePendingToolApprovalsByThread();

    const existingToolCallIds = useMemo(() => getToolCallIdsFromMessages(messages), [messages]);

    // Only show approvals that don't have a matching tool part in any message
    const unmatchedApprovals = useMemo(() => {
        const threadApprovals = pendingByThread.get(threadId) ?? [];
        return threadApprovals.filter(approval => {
            const toolCallId = getApprovalToolCallId(approval);
            if (!toolCallId) return true; // No toolCallId — always show
            // Same matching as the inline card (raw id, then canonical), so one
            // approval is never drawn both inline and here.
            return !existingToolCallIds.has(toolCallId) && !existingToolCallIds.has(canonicalizeToolCallId(toolCallId));
        });
    }, [pendingByThread, threadId, existingToolCallIds]);

    if (unmatchedApprovals.length === 0) return null;

    return (
        <div className="flex flex-col gap-3 pb-4 pl-3">
            {unmatchedApprovals.map(approval => (
                <ApprovalCard key={approval.requestId} approval={approval} />
            ))}
        </div>
    );
});
