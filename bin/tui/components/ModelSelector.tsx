/**
 * ModelSelector -- Clean overlay for selecting AI models
 *
 * Proper box-drawing frame with right border on every row.
 */
import React, { useState, useEffect } from 'react';
import { Box, Text, useInput } from 'ink';
import chalk from 'chalk';
import type { Theme } from '../themes/index.js';
import { visibleWidth } from '../themes/index.js';
import type { Model } from '../api/client.js';

interface ModelSelectorProps {
  models: Model[];
  currentModel: string;
  theme: Theme;
  width: number;
  onSelect: (model: Model) => void;
  onClose: () => void;
}

export const ModelSelector: React.FC<ModelSelectorProps> = ({
  models,
  currentModel,
  theme,
  width,
  onSelect,
  onClose,
}) => {
  const [selectedIndex, setSelectedIndex] = useState(0);
  const [filter, setFilter] = useState('');

  const filtered = models.filter(
    (m) =>
      m.name.toLowerCase().includes(filter.toLowerCase()) ||
      m.provider.toLowerCase().includes(filter.toLowerCase()) ||
      m.id.toLowerCase().includes(filter.toLowerCase()),
  );

  useEffect(() => {
    if (selectedIndex >= filtered.length) {
      setSelectedIndex(Math.max(0, filtered.length - 1));
    }
  }, [filtered.length, selectedIndex]);

  useEffect(() => {
    const idx = filtered.findIndex(
      (m) => `${m.providerId}:${m.id}` === currentModel || m.id === currentModel,
    );
    if (idx >= 0) setSelectedIndex(idx);
  }, []);

  useInput((input, key) => {
    if (key.escape) { onClose(); return; }
    if (key.return && filtered.length > 0) { onSelect(filtered[selectedIndex]); return; }
    if (key.upArrow || (key.ctrl && input === 'p')) { setSelectedIndex((i) => Math.max(0, i - 1)); return; }
    if (key.downArrow || (key.ctrl && input === 'n')) { setSelectedIndex((i) => Math.min(filtered.length - 1, i + 1)); return; }
    if (key.backspace || key.delete) { setFilter((f) => f.slice(0, -1)); return; }
    if (input && !key.ctrl && !key.meta) { setFilter((f) => f + input); }
  });

  const boxW = Math.min(62, width - 4);
  const maxItems = 14;
  const visibleStart = Math.max(0, selectedIndex - maxItems + 3);
  const visibleItems = filtered.slice(visibleStart, visibleStart + maxItems);

  const frame = (s: string) => chalk.hex(theme.overlay)(s);

  /** Build a row: │ <content padded to boxW> │ */
  const row = (content: string): string => {
    const vis = visibleWidth(content);
    const pad = Math.max(0, boxW - vis);
    return frame('│') + content + ' '.repeat(pad) + frame('│');
  };

  const title = ` Models `;

  return (
    <Box flexDirection="column">
      {/* Top border */}
      <Text>
        {frame('╭─')}
        {chalk.hex(theme.lavender)(title)}
        {frame('─'.repeat(Math.max(0, boxW - title.length - 1)))}
        {frame('╮')}
      </Text>

      {/* Search bar */}
      <Text>
        {row(
          ' ' + chalk.hex(theme.subtext)('/ ') +
          (filter
            ? chalk.hex(theme.lavender)(filter) + chalk.hex(theme.overlay)('_')
            : chalk.hex(theme.overlay)('type to filter...'))
        )}
      </Text>

      {/* Separator */}
      <Text>{frame('├' + '─'.repeat(boxW) + '┤')}</Text>

      {/* Model items */}
      {visibleItems.map((model, i) => {
        const realIndex = visibleStart + i;
        const isSelected = realIndex === selectedIndex;
        const fullId = `${model.providerId}:${model.id}`;
        const isCurrent = fullId === currentModel || model.id === currentModel;

        const name = (model.name || model.id).slice(0, 30);
        const provider = model.provider.slice(0, 12);
        const check = isCurrent ? chalk.hex(theme.green)(' *') : '';

        if (isSelected) {
          const inner = chalk.bgHex(theme.bgSecondary).hex(theme.lavender)(` > ${name}`) +
            chalk.bgHex(theme.bgSecondary).hex(theme.overlay)(` ${provider}`) +
            check;
          return <Text key={`${fullId}-${i}`}>{row(inner)}</Text>;
        }

        const inner = '   ' + chalk.hex(theme.text)(name) + ' ' + chalk.hex(theme.overlay)(provider) + check;
        return <Text key={`${fullId}-${i}`}>{row(inner)}</Text>;
      })}

      {filtered.length === 0 && (
        <Text>{row('   ' + chalk.hex(theme.overlay)('No models match filter'))}</Text>
      )}

      {/* Footer */}
      <Text>{frame('├' + '─'.repeat(boxW) + '┤')}</Text>
      <Text>
        {row(' ' + chalk.hex(theme.subtext)(`${filtered.length} models . up/down . enter . esc`))}
      </Text>
      <Text>{frame('╰' + '─'.repeat(boxW) + '╯')}</Text>
    </Box>
  );
};
