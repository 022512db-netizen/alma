/**
 * ThinkingBlock — Displays AI reasoning in italic muted style
 */
import React from 'react';
import { Text } from 'ink';
import type { Theme } from '../themes/index.js';

interface ThinkingBlockProps {
  text: string;
  theme: Theme;
  isStreaming?: boolean;
}

export const ThinkingBlock: React.FC<ThinkingBlockProps> = ({ text, theme, isStreaming }) => {
  if (!text.trim()) return null;

  const lines = text.split('\n');
  const displayLines = lines.length > 6 ? [...lines.slice(0, 2), '...', ...lines.slice(-2)] : lines;
  const summary = displayLines.join(' ').slice(0, 80);

  return (
    <Text>
      {theme.thinking('> ' + summary + (isStreaming ? '...' : ''))}
    </Text>
  );
};
