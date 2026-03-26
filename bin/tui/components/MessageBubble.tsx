/**
 * MessageBubble -- Message rendering with interleaved text and tool parts
 *
 * Parts render in streaming order: text -> tool -> text -> tool -> text
 * Thinking always renders first (before all parts).
 */
import React, { useState, useEffect, useRef } from 'react';
import { Box, Text } from 'ink';
import { renderMarkdown } from './Markdown.js';
import { ToolCall, type ToolCallData } from './ToolCall.js';
import { ThinkingBlock } from './ThinkingBlock.js';
import { Pulse } from './Pulse.js';
import type { Theme } from '../themes/index.js';
import chalk from 'chalk';
import { supportsKittyGraphics, kittyImageEscape } from '../utils/kitty-graphics.js';

// ── Thinking verbs — shown beside the breathe spinner ───────────
const THINKING_VERBS = [
    'Thinking',
    'Pondering',
    'Reasoning',
    'Reflecting',
    'Considering',
    'Analyzing',
    'Composing',
    'Crafting',
    'Formulating',
    'Weighing',
    'Mulling',
    'Deliberating',
];

const useThinkingVerb = (active: boolean): string => {
    const verbs = THINKING_VERBS;
    const [idx, setIdx] = useState(() => Math.floor(Math.random() * verbs.length));
    const timerRef = useRef<ReturnType<typeof setTimeout>>();

    useEffect(() => {
        if (!active) {
            if (timerRef.current) clearTimeout(timerRef.current);
            return;
        }
        const cycle = () => {
            const delay = 2500 + Math.random() * 2500;
            timerRef.current = setTimeout(() => {
                setIdx(prev => {
                    let next = Math.floor(Math.random() * verbs.length);
                    if (verbs.length > 1) while (next === prev) next = Math.floor(Math.random() * verbs.length);
                    return next;
                });
                cycle();
            }, delay);
        };
        cycle();
        return () => {
            if (timerRef.current) clearTimeout(timerRef.current);
        };
    }, [active, verbs.length]);

    return verbs[idx % verbs.length];
};

/** A single part of a message -- either text, a tool call, or an image */
export type MessagePart =
    | { type: 'text'; text: string }
    | { type: 'tool'; tool: ToolCallData }
    | { type: 'image'; data: string; mediaType: string; filename?: string };

export interface ChatMessage {
    id: string;
    role: 'user' | 'assistant' | 'system';
    parts: MessagePart[];
    thinking?: string;
    isStreaming?: boolean;
    isPending?: boolean;
}

interface MessageBubbleProps {
    message: ChatMessage;
    theme: Theme;
    width: number;
}

const BAR = '\u258E';

export const MessageBubble = React.memo<MessageBubbleProps>(({ message, theme, width }) => {
    const isUser = message.role === 'user';
    const isPending = message.isPending;
    const contentWidth = Math.max(width - 4, 20);
    const thinkingVerb = useThinkingVerb(!!message.isStreaming);

    const bar = isPending ? chalk.hex(theme.yellow).dim(BAR) : isUser ? theme.userBar(BAR) : theme.aiBar(BAR);

    const hasContent = message.parts.some(p => (p.type === 'text' && p.text.length > 0) || p.type === 'tool' || p.type === 'image');

    // For assistant messages, only show the bar (▎) on the very first visible
    // line. All subsequent lines use spaces to maintain indentation alignment.
    // User messages keep the bar on every line (unchanged behaviour).
    let firstBarRendered = false;
    const barPrefix = `${bar} `;
    const spacePrefix = ''; // no padding — keeps copied text clean

    /** Return barPrefix for the first visible line, spacePrefix thereafter. */
    const nextPrefix = (): string => {
        if (isUser) return barPrefix;
        if (!firstBarRendered) {
            firstBarRendered = true;
            return barPrefix;
        }
        return spacePrefix;
    };

    return (
        <Box flexDirection="column">
            {/* Thinking (always first) */}
            {message.thinking &&
                (() => {
                    const prefix = nextPrefix();
                    return (
                        <Text>
                            {prefix}
                            <ThinkingBlock text={message.thinking} theme={theme} isStreaming={message.isStreaming} width={contentWidth} />
                        </Text>
                    );
                })()}

            {/* Parts in streaming order */}
            {(() => {
                let firstText = true;
                return message.parts.map((part, i) => {
                    if (part.type === 'text' && part.text.length > 0) {
                        // Trim leading blank lines from assistant's first text part
                        let displayText = part.text;
                        if (!isUser && firstText) {
                            displayText = displayText.replace(/^\n+/, '');
                            firstText = false;
                        }
                        if (!displayText) return null;

                        // Render markdown to string and prepend bar/spaces to each line.
                        // For user messages the bar appears on every line; for assistant
                        // messages the bar only appears on the very first line of the
                        // entire message — subsequent lines get spaces for alignment.
                        const rendered = isPending ? displayText : renderMarkdown(displayText, theme, contentWidth);
                        const prefixed = isUser
                            ? rendered
                                  .split('\n')
                                  .map(line => `${bar} ${line}`)
                                  .join('\n')
                            : rendered
                                  .split('\n')
                                  .map(line => {
                                      if (!firstBarRendered) {
                                          firstBarRendered = true;
                                          return `${bar} ${line}`;
                                      }
                                      return line;
                                  })
                                  .join('\n');

                        return (
                            <Box key={i} width={contentWidth + 3}>
                                <Text>{prefixed}</Text>
                            </Box>
                        );
                    }
                    if (part.type === 'image') {
                        const prefix = isUser ? barPrefix : nextPrefix();
                        const label = part.filename || 'clipboard.png';

                        // Only attempt Kitty graphics if we have actual image data.
                        // User messages store empty data (full data sent via WS only)
                        // to avoid re-encoding hundreds of KB on every React re-render.
                        if (part.data && supportsKittyGraphics()) {
                            const IMG_COLS = 24;
                            const IMG_ROWS = 10;
                            const imgBuf = Buffer.from(part.data, 'base64');
                            const escape = kittyImageEscape(imgBuf, IMG_COLS, IMG_ROWS);
                            return (
                                <Box key={i} flexDirection="column" height={IMG_ROWS + 1}>
                                    <Text>
                                        {prefix}
                                        {escape}
                                    </Text>
                                </Box>
                            );
                        }

                        // Text placeholder (always used for user-sent images)
                        return (
                            <Text key={i}>
                                {prefix}
                                {chalk.hex(theme.blue)(`[Image: ${label}]`)}
                            </Text>
                        );
                    }
                    if (part.type === 'tool') {
                        // For assistant messages, tool calls always use space indentation
                        // (they have their own card/compact borders). For user messages
                        // keep the continuous bar.
                        const toolBarStr = isUser ? barPrefix : spacePrefix;
                        return (
                            <Box key={i} flexDirection="column">
                                <Text> </Text>
                                <ToolCall tool={part.tool} theme={theme} width={contentWidth - 2} bar={toolBarStr} />
                                <Text> </Text>
                            </Box>
                        );
                    }
                    return null;
                });
            })()}

            {/* Pending label */}
            {isPending && hasContent && (
                <Text>
                    {isUser ? barPrefix : spacePrefix}
                    <Text dimColor>{chalk.hex(theme.yellow)('queued')}</Text>
                </Text>
            )}

            {/* Pulse when streaming but no content yet */}
            {message.isStreaming &&
                !hasContent &&
                !message.thinking &&
                (() => {
                    const prefix = nextPrefix();
                    return (
                        <Text>
                            {prefix}
                            <Pulse color={[theme.mauve, theme.lavender, theme.blue]} style="breathe" label={chalk.hex(theme.overlay)(`${thinkingVerb}…`)} />
                        </Text>
                    );
                })()}

            {/* Streaming pulse at bottom */}
            {message.isStreaming && hasContent && (
                <Text>
                    {isUser ? barPrefix : spacePrefix}
                    <Pulse color={[theme.mauve, theme.lavender, theme.blue]} style="breathe" label={chalk.hex(theme.overlay)(`${thinkingVerb}…`)} />
                </Text>
            )}

            {/* Spacer */}
            <Text> </Text>
        </Box>
    );
});
