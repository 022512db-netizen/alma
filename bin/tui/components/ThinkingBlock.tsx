/**
 * ThinkingBlock — Displays AI reasoning with proper word-wrapping
 *
 * Each line is prefixed with "▎" and rendered in the theme's thinking
 * style (italic + muted color). Long lines are soft-wrapped to respect
 * the available terminal width, with CJK / fullwidth awareness.
 */
import React from 'react';
import { Text } from 'ink';
import { visibleWidth } from '../themes/index.js';
import type { Theme } from '../themes/index.js';

interface ThinkingBlockProps {
  text: string;
  theme: Theme;
  width: number;
  isStreaming?: boolean;
}

const PREFIX = '  ';
const PREFIX_WIDTH = 2; // visible width of PREFIX

/**
 * Soft-wrap a single plain-text line to fit within `maxWidth` visible
 * columns.  Splits on word boundaries when possible, otherwise forces
 * a hard break.  CJK-aware via `visibleWidth`.
 */
function wrapLine(line: string, maxWidth: number): string[] {
  if (maxWidth <= 0) return [line];
  if (visibleWidth(line) <= maxWidth) return [line];

  const result: string[] = [];
  let current = '';
  let currentWidth = 0;

  const words = line.split(/(\s+)/); // keep whitespace tokens

  for (const word of words) {
    const wordWidth = visibleWidth(word);

    // If a single word is wider than maxWidth, force character-level break
    if (wordWidth > maxWidth) {
      for (const ch of word) {
        const chWidth = visibleWidth(ch);
        if (currentWidth + chWidth > maxWidth && current.length > 0) {
          result.push(current);
          current = '';
          currentWidth = 0;
        }
        current += ch;
        currentWidth += chWidth;
      }
      continue;
    }

    if (currentWidth + wordWidth > maxWidth) {
      result.push(current);
      // Don't start a new line with pure whitespace
      if (word.trim().length === 0) {
        current = '';
        currentWidth = 0;
      } else {
        current = word;
        currentWidth = wordWidth;
      }
    } else {
      current += word;
      currentWidth += wordWidth;
    }
  }

  if (current.length > 0) result.push(current);

  return result;
}

export const ThinkingBlock: React.FC<ThinkingBlockProps> = ({
  text,
  theme,
  width,
  isStreaming,
}) => {
  if (!text.trim()) return null;

  const innerWidth = Math.max(width - PREFIX_WIDTH, 10);
  const rawLines = text.split('\n');

  // Wrap each raw line, then flatten
  const wrapped: string[] = [];
  for (const raw of rawLines) {
    if (raw.trim() === '') {
      wrapped.push('');
    } else {
      wrapped.push(...wrapLine(raw, innerWidth));
    }
  }

  // Append streaming indicator to last line
  if (isStreaming && wrapped.length > 0) {
    wrapped[wrapped.length - 1] += '…';
  }

  // Apply prefix + theme styling to every line
  const styled = wrapped
    .map((line) => theme.thinking(PREFIX + line))
    .join('\n');

  return <Text>{styled}</Text>;
};
