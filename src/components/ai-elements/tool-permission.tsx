'use client';

import { Button } from '@/components/ui/button';
import { Textarea } from '@/components/ui/textarea';
import { cn } from '@/lib/utils';
import { Check, CheckCheck, X } from 'lucide-react';
import { useState, type ComponentProps } from 'react';
import type { ToolPermissionRequest, PermissionDecisionAction } from '@/types/chat';
import { useI18n } from '@/hooks';

export interface ToolPermissionProps extends Omit<ComponentProps<'div'>, 'onSubmit'> {
    permissionRequest: ToolPermissionRequest;
    toolCallId: string;
    onDecision?: (toolCallId: string, decision: PermissionDecisionAction, reason?: string) => void;
    disabled?: boolean;
}

export const ToolPermission = ({ className, permissionRequest, toolCallId, onDecision, disabled, ...props }: ToolPermissionProps) => {
    const { t } = useI18n();
    const isPending = permissionRequest.decision === 'pending';
    const [showRejectInput, setShowRejectInput] = useState(false);
    const [rejectReason, setRejectReason] = useState('');

    const handleDecision = (decision: PermissionDecisionAction, reason?: string) => {
        console.log('[ToolPermission] handleDecision called:', { toolCallId, decision, reason, hasOnDecision: !!onDecision });
        if (!onDecision) {
            console.warn('[ToolPermission] onDecision is undefined!');
            return;
        }
        // No need to wait - parent uses optimistic update so UI updates immediately
        onDecision(toolCallId, decision, reason);
    };

    const handleReject = () => {
        handleDecision('denied', rejectReason || undefined);
        setShowRejectInput(false);
        setRejectReason('');
    };

    const handleCancelReject = () => {
        setShowRejectInput(false);
        setRejectReason('');
    };

    // Show decision status after user has decided
    if (!isPending) {
        if (permissionRequest.decision === 'approved') {
            return (
                <div className={cn('max-w-xl flex items-center gap-1 text-xs text-muted-foreground mb-4', className)} {...props}>
                    <Check className="size-3.5" />
                    {t('chat.permission.approved')}
                </div>
            );
        }
        if (permissionRequest.decision === 'approved_all') {
            return (
                <div className={cn('max-w-xl flex items-center gap-1 text-xs text-muted-foreground mb-4', className)} {...props}>
                    <CheckCheck className="size-3.5" />
                    {t('chat.permission.approvedAll')}
                </div>
            );
        }
        if (permissionRequest.decision === 'denied') {
            return (
                <div className={cn('max-w-xl flex items-center gap-1 text-xs text-muted-foreground mb-4', className)} {...props}>
                    <X className="size-3.5" />
                    {t('chat.permission.denied')}
                    {permissionRequest.denialReason && <span>: {permissionRequest.denialReason}</span>}
                </div>
            );
        }
        return null;
    }

    // No callback means we can't handle decisions
    if (!onDecision) {
        return null;
    }

    // Show reject reason input
    if (showRejectInput) {
        return (
            <div className={cn('max-w-xl space-y-2', className)} {...props}>
                <Textarea
                    placeholder={t('chat.permission.rejectReasonPlaceholder')}
                    value={rejectReason}
                    onChange={e => setRejectReason(e.target.value)}
                    className="min-h-[60px] text-sm"
                    disabled={disabled}
                    autoFocus
                />
                <div className="flex items-center gap-2">
                    <Button size="sm" variant="ghost" disabled={disabled} onClick={handleReject}>
                        <X className="size-3.5 mr-1" />
                        {t('chat.permission.reject')}
                    </Button>
                    <Button size="sm" variant="ghost" disabled={disabled} onClick={handleCancelReject}>
                        {t('common.cancel')}
                    </Button>
                </div>
            </div>
        );
    }

    // Description and button group
    return (
        <div className={cn('max-w-xl space-y-2', className)} {...props}>
            {permissionRequest.description && <p className="text-sm text-muted-foreground">{permissionRequest.description}</p>}
            <div className="flex items-center gap-1">
                <Button
                    size="sm"
                    variant="ghost"
                    className="bg-green-700/5 hover:bg-green-700/10 dark:bg-green-300/5 dark:hover:bg-green-300/10 text-green-800/60 dark:text-green-200/60"
                    disabled={disabled}
                    onClick={() => handleDecision('approved')}
                >
                    <Check className="size-3.5 mr-1" />
                    {t('chat.permission.accept')}
                </Button>
                <Button
                    size="sm"
                    variant="ghost"
                    className="bg-green-700/5 hover:bg-green-700/10 dark:bg-green-300/5 dark:hover:bg-green-300/10 text-green-800/60 dark:text-green-200/60"
                    disabled={disabled}
                    onClick={() => handleDecision('approved_all')}
                >
                    <CheckCheck className="size-3.5 mr-1" />
                    {t('chat.permission.acceptAll')}
                </Button>
                <Button
                    size="sm"
                    variant="ghost"
                    className="bg-red-700/5 hover:bg-red-700/10 dark:bg-red-300/5 dark:hover:bg-red-300/10 text-red-800/60 dark:text-red-200/60"
                    disabled={disabled}
                    onClick={() => setShowRejectInput(true)}
                >
                    <X className="size-3.5 mr-1" />
                    {t('chat.permission.rejectWithReason')}
                </Button>
            </div>
        </div>
    );
};

export default ToolPermission;
