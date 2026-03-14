/**
 * GenerativeUIBlock - Renders a registered generative UI component
 * for a tool call part. Used in ChatMessageCard when a tool call
 * matches a registered generative UI component.
 *
 * Passes isStreaming to components (e.g. WidgetRenderer) so they can
 * use morphdom for incremental streaming updates.
 */

import { memo, useMemo } from 'react';
import { getGenerativeUIComponent } from './registry';
import type { ToolUIPart, DynamicToolUIPart } from 'ai';

interface GenerativeUIBlockProps {
    /** The tool part from the message */
    part: ToolUIPart | DynamicToolUIPart;
    /** Raw tool name (already extracted) */
    toolName: string;
}

/**
 * Safely extract tool input as a plain object.
 * Handles both ToolUIPart and DynamicToolUIPart shapes.
 */
function extractToolInput(part: ToolUIPart | DynamicToolUIPart): Record<string, unknown> {
    if ('input' in part && part.input && typeof part.input === 'object') {
        return part.input as Record<string, unknown>;
    }
    if ('args' in part && part.args && typeof part.args === 'object') {
        return part.args as Record<string, unknown>;
    }
    return {};
}

/**
 * Determine if the tool call is still streaming (input not yet complete).
 */
function isToolStreaming(part: ToolUIPart | DynamicToolUIPart): boolean {
    // Tool states: partial-call → call → result
    // During streaming, state is NOT 'output-available' or 'output-error'
    return part.state !== 'output-available' && part.state !== 'output-error' && part.state !== 'output-denied';
}

export const GenerativeUIBlock = memo(function GenerativeUIBlock({ part, toolName }: GenerativeUIBlockProps) {
    const componentDef = useMemo(() => getGenerativeUIComponent(toolName), [toolName]);

    const input = useMemo(() => extractToolInput(part), [part]);

    const streaming = isToolStreaming(part);

    if (!componentDef) {
        return null;
    }

    const Component = componentDef.render;

    return (
        <div className="my-2" data-testid={`generative-ui-${toolName}`}>
            <Component {...input} isStreaming={streaming} />
        </div>
    );
});

GenerativeUIBlock.displayName = 'GenerativeUIBlock';
