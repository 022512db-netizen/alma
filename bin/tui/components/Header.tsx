/**
 * Header — Minimal top bar with connection status, app name, and model
 *
 * Design: thin separator with embedded info, background-filled
 * --- alma -------------------------------- * claude-opus-4-6 ---
 */
import React from 'react';
import { Text } from 'ink';
import chalk from 'chalk';
import type { Theme } from '../themes/index.js';
import { visibleWidth } from '../themes/index.js';

interface HeaderProps {
    theme: Theme;
    modelName: string;
    tokenCount?: number;
    isConnected: boolean;
    width: number;
}

export const Header: React.FC<HeaderProps> = ({ theme, modelName, tokenCount, isConnected, width }) => {
    const line = chalk.hex(theme.overlay)('─');
    const connDot = isConnected ? chalk.hex(theme.green)('*') : chalk.hex(theme.red)('x');
    const model = modelName || 'no model';
    const tokenStr = tokenCount ? chalk.hex(theme.overlay)(` ${(tokenCount / 1000).toFixed(1)}k`) : '';

    const left = `${line}${line} ${theme.aiLabel('Alma')} ${line}`;
    const right = `${line} ${connDot} ${chalk.hex(theme.subtext)(model)}${tokenStr} ${line}${line}`;

    const leftW = visibleWidth(left);
    const rightW = visibleWidth(right);
    const fillCount = Math.max(0, width - leftW - rightW);

    return (
        <Text>
            {left}
            {chalk.hex(theme.overlay)('─'.repeat(fillCount))}
            {right}
        </Text>
    );
};
