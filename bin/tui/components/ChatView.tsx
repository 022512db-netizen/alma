/**
 * ChatView -- Scrollable message list
 */
import React, { useEffect, useMemo, useRef, useCallback, useState } from 'react';
import { Box, Text } from 'ink';
import { homedir } from 'node:os';
import { MessageBubble, type ChatMessage } from './MessageBubble.js';
import type { Theme } from '../themes/index.js';
import { kittyImageEscape, kittyDeleteAll } from '../utils/kitty-graphics.js';
import chalk from 'chalk';

const SPINNER_FRAMES = ['⠋', '⠙', '⠹', '⠸', '⠼', '⠴', '⠦', '⠧', '⠇', '⠏'];

/** Image display config — only specify cols; terminal auto-calculates rows for square aspect. */
const IMAGE_COLS = 10;
const IMAGE_ROWS = 4; // estimated row count for the spacer box

interface ChatViewProps {
    messages: ChatMessage[];
    theme: Theme;
    width: number;
    height: number;
    scrollOffset: number;
    version?: string;
    modelName?: string;
    isConnected?: boolean;
    iconData?: Buffer | null;
    /** When true, suppress the icon (e.g. input has content or images attached). */
    suppressIcon?: boolean;
}

export const ChatView: React.FC<ChatViewProps> = ({
    messages,
    theme,
    width,
    height,
    scrollOffset,
    version,
    modelName,
    isConnected,
    iconData,
    suppressIcon,
}) => {
    const imageShown = useRef(false);
    const [spinIdx, setSpinIdx] = useState(0);

    // Spinner animation when not connected
    useEffect(() => {
        if (isConnected) return;
        const timer = setInterval(() => {
            setSpinIdx(i => (i + 1) % SPINNER_FRAMES.length);
        }, 80);
        return () => clearInterval(timer);
    }, [isConnected]);

    const showImage = useCallback(() => {
        if (!iconData || imageShown.current) return;
        const escape = kittyImageEscape(iconData, IMAGE_COLS);
        // Save cursor → move to image position → display → restore cursor
        // Row 3 = header(1) + paddingTop(1) + first content row
        // Col 3 = paddingLeft(2) + 1
        process.stdout.write(`\x1b7\x1b[3;3H${escape}\x1b8`);
        imageShown.current = true;
    }, [iconData]);

    const hideImage = useCallback(() => {
        if (!imageShown.current) return;
        process.stdout.write(kittyDeleteAll());
        imageShown.current = false;
    }, []);

    // Display image after Ink renders; clean up when messages appear or icon is suppressed
    useEffect(() => {
        if (messages.length === 0 && iconData && !suppressIcon) {
            const timer = setTimeout(showImage, 50);
            return () => clearTimeout(timer);
        }
        if (messages.length > 0 || suppressIcon) {
            hideImage();
        }
    }, [messages.length, iconData, showImage, hideImage, suppressIcon]);

    // Handle tmux window switching: delete image on SIGTSTP, redisplay on SIGCONT
    useEffect(() => {
        if (!iconData) return;

        const onSuspend = () => hideImage();
        const onResume = () => {
            if (messages.length === 0 && !suppressIcon) {
                setTimeout(showImage, 100);
            }
        };

        process.on('SIGTSTP', onSuspend);
        process.on('SIGCONT', onResume);

        return () => {
            process.removeListener('SIGTSTP', onSuspend);
            process.removeListener('SIGCONT', onResume);
        };
    }, [iconData, messages.length, showImage, hideImage, suppressIcon]);

    // Clean up on unmount
    useEffect(() => {
        return () => hideImage();
    }, [hideImage]);

    const visibleMessages = useMemo(() => {
        if (messages.length === 0) return [];
        const maxMessages = Math.max(3, Math.floor(height / 3));
        const start = Math.max(0, messages.length - maxMessages - scrollOffset);
        const end = Math.max(0, messages.length - scrollOffset);
        return messages.slice(start, end);
    }, [messages, height, scrollOffset]);

    if (messages.length === 0) {
        const cwd = process.cwd().replace(homedir(), '~');
        const infoLines = [
            `${chalk.bold.hex(theme.text)('Alma')} ${chalk.hex(theme.subtext)(`v${version || '?'}`)}`,
            `${chalk.hex(theme.subtext)(modelName || 'no model')} ${chalk.hex(theme.overlay)('·')} ${isConnected ? chalk.hex(theme.green)('Connected') : chalk.hex(theme.yellow)(SPINNER_FRAMES[spinIdx] + ' Connecting...')}`,
            `${chalk.hex(theme.overlay)(cwd)}`,
        ];

        if (iconData && !suppressIcon) {
            // Layout: spacer for image (displayed via useEffect) + info text beside it
            const spacer = ' '.repeat(IMAGE_COLS);
            return (
                <Box flexDirection="column" paddingLeft={2} paddingTop={1}>
                    <Box>
                        <Box flexDirection="column" width={IMAGE_COLS + 2}>
                            {Array.from({ length: IMAGE_ROWS }, (_, i) => (
                                <Text key={i}>{spacer}</Text>
                            ))}
                        </Box>
                        <Box flexDirection="column" marginLeft={2}>
                            {infoLines.map((line, i) => (
                                <Text key={i}>{line}</Text>
                            ))}
                        </Box>
                    </Box>
                    <Text>
                        {' '}
                        {chalk.hex(theme.subtext)('Type a message to begin. Press')} {chalk.hex(theme.lavender)('?')} {chalk.hex(theme.subtext)('for help.')}
                    </Text>
                    <Text> </Text>
                </Box>
            );
        }

        // No Kitty graphics — text-only welcome screen
        return (
            <Box flexDirection="column" paddingLeft={2} paddingTop={1}>
                <Text> </Text>
                <Text>
                    {'  '}
                    {chalk.bold.hex(theme.text)('Welcome to')} {theme.aiLabel('Alma')}
                </Text>
                <Text> </Text>
                {infoLines.map((line, i) => (
                    <Text key={i}>
                        {'  '}
                        {line}
                    </Text>
                ))}
                <Text> </Text>
                <Text>
                    {'  '}
                    {chalk.hex(theme.subtext)('Type a message to begin. Press')} {chalk.hex(theme.lavender)('?')} {chalk.hex(theme.subtext)('for help.')}
                </Text>
                <Text> </Text>
            </Box>
        );
    }

    return (
        <Box flexDirection="column" paddingLeft={1}>
            {visibleMessages.map(msg => (
                <MessageBubble key={msg.id} message={msg} theme={theme} width={width} />
            ))}
        </Box>
    );
};
