'use client';

import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { ShieldAlert, ShieldCheck, ShieldX, Loader2 } from 'lucide-react';
import type { ComponentProps } from 'react';
import type { ToolPermissionRequest, PermissionDecision, PermissionDecisionAction } from '@/types/chat';

export interface ToolPermissionProps extends Omit<ComponentProps<'div'>, 'onSubmit'> {
    permissionRequest: ToolPermissionRequest;
    toolCallId: string;
    onDecision?: (toolCallId: string, decision: PermissionDecisionAction) => void;
    disabled?: boolean;
}

const getDecisionBadge = (decision: PermissionDecision) => {
    const config = {
        pending: {
            icon: <ShieldAlert className="size-3.5" />,
            label: 'Awaiting approval',
            className: 'bg-amber-100 text-amber-800 dark:bg-amber-900/30 dark:text-amber-400',
        },
        approved: {
            icon: <ShieldCheck className="size-3.5" />,
            label: 'Approved',
            className: 'bg-green-100 text-green-800 dark:bg-green-900/30 dark:text-green-400',
        },
        denied: {
            icon: <ShieldX className="size-3.5" />,
            label: 'Denied',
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
    const isPending = permissionRequest.decision === 'pending';

    return (
        <div
            className={cn(
                'rounded-lg border p-4 space-y-3',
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
                {getDecisionBadge(permissionRequest.decision)}
            </div>

            <p className="text-sm text-muted-foreground leading-relaxed">{permissionRequest.description}</p>

            {isPending && onDecision && (
                <div className="flex items-center gap-2 pt-1">
                    <Button
                        size="sm"
                        variant="default"
                        className="bg-green-600 hover:bg-green-700 text-white"
                        disabled={disabled}
                        onClick={() => onDecision(toolCallId, 'approved')}
                    >
                        {disabled ? <Loader2 className="size-3.5 mr-1.5 animate-spin" /> : <ShieldCheck className="size-3.5 mr-1.5" />}
                        Approve
                    </Button>
                    <Button
                        size="sm"
                        variant="outline"
                        className="text-red-600 hover:text-red-700 hover:bg-red-50 dark:hover:bg-red-950/30"
                        disabled={disabled}
                        onClick={() => onDecision(toolCallId, 'denied')}
                    >
                        {disabled ? <Loader2 className="size-3.5 mr-1.5 animate-spin" /> : <ShieldX className="size-3.5 mr-1.5" />}
                        Deny
                    </Button>
                </div>
            )}

            {permissionRequest.decidedAt && (
                <p className="text-xs text-muted-foreground">Decided at: {new Date(permissionRequest.decidedAt).toLocaleString()}</p>
            )}
        </div>
    );
};

export default ToolPermission;
