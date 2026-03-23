/**
 * MessageBubble -- Message rendering with interleaved text and tool parts
 *
 * Parts render in streaming order: text -> tool -> text -> tool -> text
 * Thinking always renders first (before all parts).
 */
import React, { useState, useEffect, useRef } from 'react';
import { Box, Text } from 'ink';
import { Markdown, renderMarkdown } from './Markdown.js';
import { ToolCall, type ToolCallData } from './ToolCall.js';
import { ThinkingBlock } from './ThinkingBlock.js';
import { Pulse } from './Pulse.js';
import type { Theme } from '../themes/index.js';
import chalk from 'chalk';

// ── Thinking verbs — shown beside the breathe spinner ───────────
const THINKING_VERBS = [
  'Thinking', 'Pondering', 'Reasoning', 'Reflecting',
  'Considering', 'Analyzing', 'Composing', 'Crafting',
  'Formulating', 'Weighing', 'Mulling', 'Deliberating',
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
        setIdx((prev) => {
          let next = Math.floor(Math.random() * verbs.length);
          if (verbs.length > 1) while (next === prev) next = Math.floor(Math.random() * verbs.length);
          return next;
        });
        cycle();
      }, delay);
    };
    cycle();
    return () => { if (timerRef.current) clearTimeout(timerRef.current); };
  }, [active]);

  return verbs[idx % verbs.length];
};

/** A single part of a message -- either text or a tool call */
export type MessagePart =
  | { type: 'text'; text: string }
  | { type: 'tool'; tool: ToolCallData };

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

export const MessageBubble: React.FC<MessageBubbleProps> = ({ message, theme, width }) => {
  const isUser = message.role === 'user';
  const isPending = message.isPending;
  const contentWidth = Math.max(width - 4, 20);
  const thinkingVerb = useThinkingVerb(!!message.isStreaming);

  const bar = isPending
    ? chalk.hex(theme.yellow).dim(BAR)
    : isUser
      ? theme.userBar(BAR)
      : theme.aiBar(BAR);

  const hasContent = message.parts.some(
    (p) => (p.type === 'text' && p.text.length > 0) || p.type === 'tool',
  );

  return (
    <Box flexDirection="column">
      {/* Thinking (always first) */}
      {message.thinking && (
        <Text>
          {bar} <ThinkingBlock text={message.thinking} theme={theme} isStreaming={message.isStreaming} />
        </Text>
      )}

      {/* Parts in streaming order */}
      {(() => { let firstText = true; return message.parts.map((part, i) => {
        if (part.type === 'text' && part.text.length > 0) {
          // Trim leading blank lines from assistant's first text part
          let displayText = part.text;
          if (!isUser && firstText) { displayText = displayText.replace(/^\n+/, ''); firstText = false; }
          if (!displayText) return null;

          // Render markdown to string and prepend bar to every line
          // so the purple gutter is continuous across wrapped text
          const rendered = isPending ? displayText : renderMarkdown(displayText, theme, contentWidth);
          const prefixed = rendered.split('\n').map((line) => `${bar} ${line}`).join('\n');

          return (
            <Box key={i} width={contentWidth + 3}>
              <Text>{prefixed}</Text>
            </Box>
          );
        }
        if (part.type === 'tool') {
          return (
            <Box key={i}>
              <ToolCall tool={part.tool} theme={theme} width={contentWidth - 2} bar={`${bar} `} />
            </Box>
          );
        }
        return null;
      }); })()}

      {/* Pending label */}
      {isPending && hasContent && (
        <Text>
          {bar}{' '}
          <Text dimColor>{chalk.hex(theme.yellow)('queued')}</Text>
        </Text>
      )}

      {/* Pulse when streaming but no content yet */}
      {message.isStreaming && !hasContent && !message.thinking && (
        <Text>
          {bar}{' '}
          <Pulse color={[theme.mauve, theme.lavender, theme.blue]} style="breathe" label={chalk.hex(theme.overlay)(`${thinkingVerb}…`)} />
        </Text>
      )}

      {/* Streaming pulse at bottom */}
      {message.isStreaming && hasContent && (
        <Text>
          {bar}{' '}
          <Pulse color={[theme.mauve, theme.lavender, theme.blue]} style="breathe" label={chalk.hex(theme.overlay)(`${thinkingVerb}…`)} />
        </Text>
      )}

      {/* Spacer */}
      <Text> </Text>
    </Box>
  );
};
