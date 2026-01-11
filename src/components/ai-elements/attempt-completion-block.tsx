'use client';

import { memo, useMemo } from 'react';
import { cn } from '@/lib/utils';
import type { ToolUIPart, DynamicToolUIPart } from 'ai';
import { CheckCircle2, Loader2 } from 'lucide-react';

interface AttemptCompletionBlockProps {
    part: ToolUIPart | DynamicToolUIPart;
}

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
    const isProcessing = state === 'input-available' || state === 'input-streaming';

    // Don't render anything if no result yet and still streaming input
    if (!result && state === 'input-streaming') {
        return null;
    }

    return (
        <div className="my-3 flex items-start gap-2.5 max-w-xl">
            <div
                className={cn(
                    'mt-0.5 flex size-5 shrink-0 items-center justify-center rounded-full',
                    isCompleted ? 'text-emerald-500' : 'text-muted-foreground'
                )}
            >
                {isProcessing ? <Loader2 className="size-4 animate-spin" /> : <CheckCircle2 className="size-5" />}
            </div>
            <div className="flex-1 min-w-0">
                {result ? (
                    <p className="text-base leading-relaxed text-foreground whitespace-pre-wrap break-words">{result}</p>
                ) : (
                    <p className="text-base text-muted-foreground italic">Processing...</p>
                )}
            </div>
        </div>
    );
});
