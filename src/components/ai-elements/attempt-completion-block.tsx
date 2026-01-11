'use client';

import { memo, useMemo } from 'react';
import type { ToolUIPart, DynamicToolUIPart } from 'ai';
import { Response } from './response';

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
    const isStreaming = state === 'input-streaming';

    // Don't render anything if no result
    if (!result) {
        return null;
    }

    return <Response isStreaming={isStreaming}>{result}</Response>;
});
