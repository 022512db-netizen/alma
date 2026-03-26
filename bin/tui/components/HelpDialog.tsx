/**
 * HelpDialog — Keyboard shortcuts with accent-highlighted keys
 */
import React from 'react';
import { Box, Text, useInput } from 'ink';
import chalk from 'chalk';
import type { Theme } from '../themes/index.js';

interface HelpDialogProps {
    theme: Theme;
    width: number;
    onClose: () => void;
}

const shortcuts = [
    { key: 'Enter', desc: 'Send message' },
    { key: 'Alt+Enter', desc: 'Insert newline' },
    { key: 'Ctrl+V', desc: 'Paste image/text' },
    { key: 'Ctrl+X', desc: 'Remove attached image' },
    { key: 'Ctrl+C', desc: 'Cancel / Quit (2x)' },
    { key: 'Ctrl+N', desc: 'New session' },
    { key: 'Ctrl+S', desc: 'Switch session' },
    { key: 'Ctrl+O', desc: 'Select model' },
    { key: 'Ctrl+T', desc: 'Cycle theme' },
    { key: 'Ctrl+L', desc: 'Clear chat' },
    { key: 'Ctrl+?', desc: 'Toggle help' },
    { key: 'Esc', desc: 'Close dialog' },
    { key: 'PgUp/Dn', desc: 'Scroll messages' },
];

export const HelpDialog: React.FC<HelpDialogProps> = ({ theme, width, onClose }) => {
    useInput((_input, key) => {
        if (key.escape || key.return) {
            onClose();
        }
    });

    const boxW = Math.min(46, width - 4);
    const title = ` Keyboard Shortcuts `;

    return (
        <Box flexDirection="column">
            <Text>
                {chalk.hex(theme.overlay)('╭─')}
                {chalk.hex(theme.lavender)(title)}
                {chalk.hex(theme.overlay)('─'.repeat(Math.max(0, boxW - title.length - 1)))}
                {chalk.hex(theme.overlay)('╮')}
            </Text>
            <Text>{chalk.hex(theme.overlay)('│')}</Text>

            {shortcuts.map(s => (
                <Text key={s.key}>
                    {chalk.hex(theme.overlay)('│')}
                    {'  '}
                    {chalk.bgHex(theme.bgSecondary).hex(theme.lavender)(` ${s.key.padEnd(10)} `)} {chalk.hex(theme.text)(s.desc)}
                </Text>
            ))}

            <Text>{chalk.hex(theme.overlay)('│')}</Text>
            <Text>{chalk.hex(theme.overlay)('├' + '─'.repeat(boxW) + '┤')}</Text>
            <Text>
                {chalk.hex(theme.overlay)('│')} {chalk.hex(theme.subtext)('Press Esc or Enter to close')}
            </Text>
            <Text>{chalk.hex(theme.overlay)('╰' + '─'.repeat(boxW) + '╯')}</Text>
        </Box>
    );
};
