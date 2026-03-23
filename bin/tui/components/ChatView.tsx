/**
 * ChatView -- Scrollable message list
 */
import React, { useMemo } from 'react';
import { Box, Text } from 'ink';
import { MessageBubble, type ChatMessage } from './MessageBubble.js';
import type { Theme } from '../themes/index.js';
import chalk from 'chalk';

interface ChatViewProps {
  messages: ChatMessage[];
  theme: Theme;
  width: number;
  height: number;
  scrollOffset: number;
}

export const ChatView: React.FC<ChatViewProps> = ({
  messages,
  theme,
  width,
  height,
  scrollOffset,
}) => {
  const visibleMessages = useMemo(() => {
    if (messages.length === 0) return [];
    const maxMessages = Math.max(3, Math.floor(height / 3));
    const start = Math.max(0, messages.length - maxMessages - scrollOffset);
    const end = Math.max(0, messages.length - scrollOffset);
    return messages.slice(start, end);
  }, [messages, height, scrollOffset]);

  if (messages.length === 0) {
    return (
      <Box flexDirection="column" paddingLeft={2} paddingTop={1}>
        <Text> </Text>
        <Text>
          {'  '}
          {chalk.bold.hex(theme.text)('Welcome to')}{' '}
          {theme.aiLabel('Alma')}
        </Text>
        <Text> </Text>
        <Text>
          {'  '}
          {chalk.hex(theme.subtext)('Type a message to begin. Press')}{' '}
          {chalk.hex(theme.lavender)('?')}{' '}
          {chalk.hex(theme.subtext)('for help.')}
        </Text>
        <Text> </Text>
      </Box>
    );
  }

  return (
    <Box flexDirection="column" paddingLeft={1}>
      {visibleMessages.map((msg) => (
        <MessageBubble key={msg.id} message={msg} theme={theme} width={width} />
      ))}
    </Box>
  );
};
