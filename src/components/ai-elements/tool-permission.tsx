'use client';

import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Textarea } from '@/components/ui/textarea';
import { cn } from '@/lib/utils';
import { ShieldAlert, ShieldCheck, ShieldX, Loader2, CheckCheck, X } from 'lucide-react';
import { useState, type ComponentProps } from 'react';
import type { ToolPermissionRequest, PermissionDecision, PermissionDecisionAction } from '@/types/chat';
import { useI18n } from '@/hooks';

export interface ToolPermissionProps extends Omit<ComponentProps<'div'>, 'onSubmit'> {
    permissionRequest: ToolPermissionRequest;
    toolCallId: string;
    onDecision?: (toolCallId: string, decision: PermissionDecisionAction, reason?: string) => void;
    disabled?: boolean;
}

const getDecisionBadge = (decision: PermissionDecision, t: (key: string) => string) => {
    const config = {
        pending: {
            icon: <ShieldAlert className="size-3.5" />,
            label: t('chat.permission.awaitingApproval'),
            className: 'bg-amber-100 text-amber-800 dark:bg-amber-900/30 dark:text-amber-400',
        },
        approved: {
            icon: <ShieldCheck className="size-3.5" />,
            label: t('chat.permission.approved'),
            className: 'bg-green-100 text-green-800 dark:bg-green-900/30 dark:text-green-400',
        },
        denied: {
            icon: <ShieldX className="size-3.5" />,
            label: t('chat.permission.denied'),
            className: 'bg-red-100 text-red-800 dark:bg-red-900/30 dark:text-red-400',
        },
    } as const;

    const { icon, label, className } = config[decision];

    return (
        <Badge className={cn('rounded-full text-xs flex items-center gap-1 border-0', className)} variant="secondary">
            {icon}
            {label}
        </Badge>
    );
};

export const ToolPermission = ({ className, permissionRequest, toolCallId, onDecision, disabled, ...props }: ToolPermissionProps) => {
    const { t } = useI18n();
    const isPending = permissionRequest.decision === 'pending';
    const [showRejectInput, setShowRejectInput] = useState(false);
    const [rejectReason, setRejectReason] = useState('');
    const [isSubmitting, setIsSubmitting] = useState<'approved' | 'approved_all' | 'denied' | null>(null);

    const handleDecision = async (decision: PermissionDecisionAction, reason?: string) => {
        if (!onDecision) return;
        setIsSubmitting(decision);
        try {
            await onDecision(toolCallId, decision, reason);
        } finally {
            setIsSubmitting(null);
        }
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

    return (
        <div
            className={cn(
                'max-w-xl rounded-lg border p-4 space-y-3',
                isPending ? 'border-amber-300 bg-amber-50/50 dark:border-amber-700/50 dark:bg-amber-950/20' : 'border-border bg-muted/30',
                className
            )}
            {...props}
        >
            <div className="flex items-start justify-between gap-3">
                <div className="flex items-center gap-2">
                    <ShieldAlert className={cn('size-5 flex-shrink-0', isPending ? 'text-amber-600 dark:text-amber-400' : 'text-muted-foreground')} />
                    <h4 className="font-medium text-sm">{permissionRequest.title}</h4>
                </div>
                {getDecisionBadge(permissionRequest.decision, t)}
            </div>

            <p className="text-sm text-muted-foreground leading-relaxed">{permissionRequest.description}</p>

            {isPending && onDecision && !showRejectInput && (
                <div className="flex items-center gap-2 pt-1">
                    <Button
                        size="sm"
                        variant="default"
                        className="bg-green-600 hover:bg-green-700 text-white"
                        disabled={disabled || isSubmitting !== null}
                        onClick={() => handleDecision('approved')}
                    >
                        {isSubmitting === 'approved' ? <Loader2 className="size-3.5 mr-1.5 animate-spin" /> : <ShieldCheck className="size-3.5 mr-1.5" />}
                        {t('chat.permission.accept')}
                    </Button>
                    <Button
                        size="sm"
                        variant="outline"
                        className="text-green-600 hover:text-green-700 hover:bg-green-50 dark:hover:bg-green-950/30"
                        disabled={disabled || isSubmitting !== null}
                        onClick={() => handleDecision('approved_all')}
                    >
                        {isSubmitting === 'approved_all' ? <Loader2 className="size-3.5 mr-1.5 animate-spin" /> : <CheckCheck className="size-3.5 mr-1.5" />}
                        {t('chat.permission.acceptAll')}
                    </Button>
                    <Button
                        size="sm"
                        variant="outline"
                        className="text-red-600 hover:text-red-700 hover:bg-red-50 dark:hover:bg-red-950/30"
                        disabled={disabled || isSubmitting !== null}
                        onClick={() => setShowRejectInput(true)}
                    >
                        <ShieldX className="size-3.5 mr-1.5" />
                        {t('chat.permission.rejectWithReason')}
                    </Button>
                </div>
            )}

            {isPending && onDecision && showRejectInput && (
                <div className="space-y-2 pt-1">
                    <Textarea
                        placeholder={t('chat.permission.rejectReasonPlaceholder')}
                        value={rejectReason}
                        onChange={e => setRejectReason(e.target.value)}
                        className="min-h-[80px] text-sm"
                        disabled={disabled || isSubmitting !== null}
                    />
                    <div className="flex items-center gap-2">
                        <Button size="sm" variant="destructive" disabled={disabled || isSubmitting !== null} onClick={handleReject}>
                            {isSubmitting === 'denied' ? <Loader2 className="size-3.5 mr-1.5 animate-spin" /> : <ShieldX className="size-3.5 mr-1.5" />}
                            {t('chat.permission.reject')}
                        </Button>
                        <Button size="sm" variant="ghost" disabled={disabled || isSubmitting !== null} onClick={handleCancelReject}>
                            <X className="size-3.5 mr-1.5" />
                            {t('common.cancel')}
                        </Button>
                    </div>
                </div>
            )}

            {permissionRequest.decision === 'denied' && permissionRequest.denialReason && (
                <div className="text-sm text-red-600 dark:text-red-400 bg-red-50 dark:bg-red-950/30 rounded p-2">
                    <span className="font-medium">{t('chat.permission.reason')}:</span> {permissionRequest.denialReason}
                </div>
            )}

            {permissionRequest.decidedAt && (
                <p className="text-xs text-muted-foreground">
                    {t('chat.permission.decidedAt')}: {new Date(permissionRequest.decidedAt).toLocaleString()}
                </p>
            )}
        </div>
    );
};

export default ToolPermission;
