/**
 * StatusBar -- Minimal status line matching the TUI's clean aesthetic
 *
 * Design: dim text segments separated by dots, no background pills.
 * Blends with the line-and-bar visual language used everywhere else.
 *
 *   ctrl+/ help  .  session-title  ............  claude-opus-4-6  .  1.2k
 */
import React from 'react';
import { Text } from 'ink';
import chalk from 'chalk';
import type { Theme } from '../themes/index.js';
import { visibleWidth } from '../themes/index.js';

interface StatusBarProps {
  theme: Theme;
  width: number;
  threadTitle?: string;
  tokenCount?: number;
  modelName?: string;
}

export const StatusBar: React.FC<StatusBarProps> = ({
  theme,
  width,
  threadTitle,
  tokenCount,
  modelName,
}) => {
  const dim = (s: string) => chalk.hex(theme.overlay)(s);
  const sub = (s: string) => chalk.hex(theme.subtext)(s);
  const dot = dim(' . ');

  // Left side
  const help = dim('ctrl+? help');
  const modelSwitch = dim('ctrl+o model');

  const title = threadTitle
    ? sub(threadTitle.length > 30 ? threadTitle.slice(0, 29) + '..' : threadTitle)
    : '';

  // Right side
  const model = modelName
    ? chalk.hex(theme.mauve)(modelName.replace(/^[^:]+:/, ''))
    : dim('no model');

  const tokens = tokenCount
    ? dim((tokenCount / 1000).toFixed(1) + 'k')
    : '';

  // Build segments
  const leftParts = [help, modelSwitch];
  if (title) leftParts.push(title);
  const left = leftParts.join(dot);

  const rightParts = [model];
  if (tokens) rightParts.push(tokens);
  const right = rightParts.join(dot);

  const leftW = visibleWidth(left);
  const rightW = visibleWidth(right);
  const gap = Math.max(1, width - leftW - rightW);
  const fill = ' '.repeat(gap);

  return (
    <Text>{left}{fill}{right}</Text>
  );
};
