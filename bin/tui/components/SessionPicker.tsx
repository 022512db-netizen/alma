/**
 * SessionPicker -- Clean overlay for selecting threads
 *
 * Proper box-drawing frame with right border on every row.
 */
import React, { useState, useEffect } from 'react';
import { Box, Text, useInput } from 'ink';
import chalk from 'chalk';
import type { Theme } from '../themes/index.js';
import { visibleWidth } from '../themes/index.js';
import type { Thread } from '../api/client.js';

interface SessionPickerProps {
  threads: Thread[];
  currentThreadId: string | null;
  theme: Theme;
  width: number;
  onSelect: (thread: Thread) => void;
  onClose: () => void;
}

function timeAgo(dateStr: string): string {
  const now = Date.now();
  const then = new Date(dateStr).getTime();
  const diffMs = now - then;
  const mins = Math.floor(diffMs / 60000);
  if (mins < 1) return 'just now';
  if (mins < 60) return `${mins}m ago`;
  const hours = Math.floor(mins / 60);
  if (hours < 24) return `${hours}h ago`;
  const days = Math.floor(hours / 24);
  if (days < 7) return `${days}d ago`;
  return new Date(dateStr).toLocaleDateString();
}

export const SessionPicker: React.FC<SessionPickerProps> = ({
  threads,
  currentThreadId,
  theme,
  width,
  onSelect,
  onClose,
}) => {
  const [selectedIndex, setSelectedIndex] = useState(0);
  const maxItems = 15;

  useEffect(() => {
    if (selectedIndex >= threads.length) {
      setSelectedIndex(Math.max(0, threads.length - 1));
    }
  }, [threads.length, selectedIndex]);

  useInput((input, key) => {
    if (key.escape) { onClose(); return; }
    if (key.return && threads.length > 0) { onSelect(threads[selectedIndex]); return; }
    if (key.upArrow || (key.ctrl && input === 'p')) { setSelectedIndex((i) => Math.max(0, i - 1)); return; }
    if (key.downArrow || (key.ctrl && input === 'n')) { setSelectedIndex((i) => Math.min(threads.length - 1, i + 1)); return; }
  });

  const boxW = Math.min(62, width - 4);
  const visibleStart = Math.max(0, selectedIndex - maxItems + 3);
  const visibleItems = threads.slice(visibleStart, visibleStart + maxItems);

  const frame = (s: string) => chalk.hex(theme.overlay)(s);

  /** Build a row: │ <content padded to boxW> │ */
  const row = (content: string): string => {
    const vis = visibleWidth(content);
    const pad = Math.max(0, boxW - vis);
    return frame('│') + content + ' '.repeat(pad) + frame('│');
  };

  const title = ` Sessions `;

  return (
    <Box flexDirection="column">
      {/* Top border */}
      <Text>
        {frame('╭─')}
        {chalk.hex(theme.lavender)(title)}
        {frame('─'.repeat(Math.max(0, boxW - title.length - 1)))}
        {frame('╮')}
      </Text>

      {/* Session items */}
      {visibleItems.map((thread, i) => {
        const realIndex = visibleStart + i;
        const isSelected = realIndex === selectedIndex;
        const isCurrent = thread.id === currentThreadId;
        const titleStr = (thread.title || 'Untitled').slice(0, 36);
        const time = timeAgo(thread.updatedAt || thread.createdAt);
        const dot = isCurrent ? chalk.hex(theme.green)(' *') : '';

        if (isSelected) {
          const inner = chalk.bgHex(theme.bgSecondary).hex(theme.lavender)(` > ${titleStr}`) +
            chalk.bgHex(theme.bgSecondary).hex(theme.overlay)(` ${time}`) +
            dot;
          return <Text key={thread.id}>{row(inner)}</Text>;
        }

        const inner = '   ' + chalk.hex(theme.text)(titleStr) + ' ' + chalk.hex(theme.overlay)(time) + dot;
        return <Text key={thread.id}>{row(inner)}</Text>;
      })}

      {threads.length === 0 && (
        <Text>{row('   ' + chalk.hex(theme.overlay)('No sessions yet'))}</Text>
      )}

      {/* Footer */}
      <Text>{frame('├' + '─'.repeat(boxW) + '┤')}</Text>
      <Text>
        {row(' ' + chalk.hex(theme.subtext)(`${threads.length} sessions . up/down . enter . esc`))}
      </Text>
      <Text>{frame('╰' + '─'.repeat(boxW) + '╯')}</Text>
    </Box>
  );
};
