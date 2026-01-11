'use client';

import { memo, useMemo } from 'react';
import { Badge } from '@/components/ui/badge';
import { cn } from '@/lib/utils';
import type { ToolUIPart, DynamicToolUIPart } from 'ai';
import { CheckCircleIcon, CircleIcon, ClockIcon, SparklesIcon, XCircleIcon } from 'lucide-react';

interface AttemptCompletionBlockProps {
    part: ToolUIPart | DynamicToolUIPart;
}

type ToolState = ToolUIPart['state'];

const getStatusBadge = (status: ToolState) => {
    const labels: Record<ToolState, string> = {
        'input-streaming': 'Pending',
        'input-available': 'Running',
        'output-available': 'Completed',
        'output-error': 'Error',
        'output-denied': 'Denied',
        'approval-requested': 'Approval Requested',
        'approval-responded': 'Approval Responded',
    };

    const icons: Record<ToolState, React.ReactNode> = {
        'input-streaming': <CircleIcon className="size-4" />,
        'input-available': <ClockIcon className="size-4 animate-pulse" />,
        'output-available': <CheckCircleIcon className="size-4 text-green-600" />,
        'output-error': <XCircleIcon className="size-4 text-red-600" />,
        'output-denied': <XCircleIcon className="size-4 text-red-600" />,
        'approval-requested': <ClockIcon className="size-4" />,
        'approval-responded': <CheckCircleIcon className="size-4" />,
    };

    return (
        <Badge className="rounded-full text-xs flex items-center gap-1" variant="secondary">
            {icons[status]}
            {labels[status]}
        </Badge>
    );
};

// Extract result from AttemptCompletion tool input or output
const getCompletionResult = (part: ToolUIPart | DynamicToolUIPart): string | null => {
    // First try to get from input (the result parameter passed to the tool)
    const input = 'input' in part ? part.input : undefined;
    if (typeof input === 'object' && input !== null) {
        const inputObj = input as Record<string, unknown>;
        if (typeof inputObj.result === 'string' && inputObj.result) {
            return inputObj.result;
        }
    }

    // Fall back to output
    const output = 'output' in part ? part.output : undefined;
    if (typeof output === 'object' && output !== null) {
        const outputObj = output as Record<string, unknown>;
        if (typeof outputObj.result === 'string' && outputObj.result) {
            return outputObj.result;
        }
    }

    return null;
};

export const AttemptCompletionBlock = memo(function AttemptCompletionBlock({ part }: AttemptCompletionBlockProps) {
    const result = useMemo(() => getCompletionResult(part), [part]);
    const state = part.state;
    const isCompleted = state === 'output-available';
    const hasError = state === 'output-error';

    // Don't render anything if no result yet and still streaming input
    if (!result && state === 'input-streaming') {
        return null;
    }

    return (
        <div
            className={cn(
                'my-3 w-full max-w-xl rounded-md border p-4',
                isCompleted && 'border-green-500/30 bg-green-500/5',
                hasError && 'border-red-500/30 bg-red-500/5',
                !isCompleted && !hasError && 'border-border'
            )}
        >
            <div className="flex items-center gap-2 mb-3">
                <SparklesIcon className={cn('size-5', isCompleted ? 'text-green-600' : 'text-muted-foreground')} />
                <span className="font-medium text-sm">Task Completion</span>
                {getStatusBadge(state)}
            </div>
            {result && (
                <div className="rounded-md bg-background/60 border border-border/60 p-3">
                    <p className="text-sm whitespace-pre-wrap break-words">{result}</p>
                </div>
            )}
            {!result && state === 'input-available' && (
                <div className="rounded-md bg-muted/40 border border-dashed border-border/60 p-3">
                    <p className="text-sm text-muted-foreground italic">Processing completion...</p>
                </div>
            )}
        </div>
    );
});
