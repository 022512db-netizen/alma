'use client';

import { memo, useMemo } from 'react';
import type { ToolUIPart, DynamicToolUIPart } from 'ai';
import { Response } from './response';
import { getCompletionResult } from '@/lib/completionResult';

interface AttemptCompletionBlockProps {
    part: ToolUIPart | DynamicToolUIPart;
}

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
