/**
 * Alma TUI -- Main Application (OpenCode-inspired)
 *
 * Layout: header -> chat -> progress -> separator -> input -> statusbar
 *
 * Users can type and submit messages while generating.
 * They get queued as pending and sent after the current generation.
 */
import React, { useState, useCallback, useEffect, useRef, useMemo } from 'react';
import { Box, Text, useApp, useInput, useStdin, useStdout } from 'ink';
import chalk from 'chalk';
import stringWidth from 'string-width';
import { Header } from './components/Header.js';
import { ChatView } from './components/ChatView.js';
import { StatusBar } from './components/StatusBar.js';
import { ModelSelector } from './components/ModelSelector.js';
import { SessionPicker } from './components/SessionPicker.js';
import { HelpDialog } from './components/HelpDialog.js';
import { useChat, type ProgressStatus, type ImageAttachment } from './hooks/useChat.js';
import { useModels } from './hooks/useModels.js';
import { useThreads } from './hooks/useThreads.js';
import { themes, themeNames, type Theme } from './themes/index.js';
import { getClipboardImage, getClipboardText } from './utils/clipboard.js';

interface AppProps {
    version?: string;
    iconData?: Buffer | null;
}

type Overlay = 'none' | 'model' | 'session' | 'help';

/** Render progress indicators inline */
function renderProgress(progress: ProgressStatus, theme: Theme): string | null {
    const parts: string[] = [];

    if (progress.memory) {
        const m = progress.memory;
        if (m.stage === 'retrieving') {
            parts.push(chalk.hex(theme.teal)('*') + chalk.hex(theme.subtext)(' Resuming memories...'));
        } else if (m.stage === 'ready') {
            const n = m.count ?? 0;
            parts.push(chalk.hex(theme.green)('ok') + chalk.hex(theme.subtext)(` ${n} memories`));
        }
    }

    if (progress.skill) {
        const s = progress.skill;
        if (s.stage === 'analyzing' || s.stage === 'selecting') {
            parts.push(chalk.hex(theme.lavender)('*') + chalk.hex(theme.subtext)(' Analyzing skills...'));
        } else if (s.stage === 'ready') {
            const label = s.count && s.count > 0 ? `${s.count} skills` : 'no skills needed';
            parts.push(chalk.hex(theme.green)('ok') + chalk.hex(theme.subtext)(` ${label}`));
        }
    }

    if (progress.toolAnalysis) {
        const t = progress.toolAnalysis;
        if (t.stage !== 'ready') {
            parts.push(chalk.hex(theme.peach)('*') + chalk.hex(theme.subtext)(' Analyzing tools...'));
        }
    }

    if (parts.length === 0) return null;
    return parts.join(chalk.hex(theme.overlay)('  |  '));
}

// ── Multi-line input helpers ──────────────────────────────────────

/** Maximum number of visible input lines before scrolling */
const MAX_INPUT_LINES = 8;

interface VisualLine {
    text: string;
    startIdx: number; // index in the flat input string
    endIdx: number; // exclusive end index
}

/** Break input text into visual lines respecting newlines and CJK-aware wrapping. */
function computeVisualLines(text: string, maxWidth: number): VisualLine[] {
    if (!text) return [{ text: '', startIdx: 0, endIdx: 0 }];

    const lines: VisualLine[] = [];
    let lineStart = 0;
    let lineText = '';
    let lineWidth = 0;

    for (let i = 0; i < text.length; i++) {
        const ch = text[i];

        if (ch === '\n') {
            lines.push({ text: lineText, startIdx: lineStart, endIdx: i });
            lineStart = i + 1;
            lineText = '';
            lineWidth = 0;
            continue;
        }

        const chW = stringWidth(ch);
        if (lineWidth + chW > maxWidth && lineText.length > 0) {
            lines.push({ text: lineText, startIdx: lineStart, endIdx: i });
            lineStart = i;
            lineText = ch;
            lineWidth = chW;
        } else {
            lineText += ch;
            lineWidth += chW;
        }
    }

    lines.push({ text: lineText, startIdx: lineStart, endIdx: text.length });
    return lines;
}

/** Map a flat cursor position to a visual (row, charOffset) pair. */
function flatToVisual(lines: VisualLine[], flatPos: number): { row: number; charOff: number } {
    for (let row = 0; row < lines.length; row++) {
        const line = lines[row];
        if (flatPos >= line.startIdx && flatPos <= line.endIdx) {
            return { row, charOff: flatPos - line.startIdx };
        }
    }
    const last = lines[lines.length - 1];
    return { row: lines.length - 1, charOff: last.endIdx - last.startIdx };
}

/** Map a visual (row, displayCol) back to a flat string index. */
function visualToFlat(lines: VisualLine[], row: number, displayCol: number): number {
    if (row >= lines.length) row = lines.length - 1;
    if (row < 0) row = 0;
    const line = lines[row];
    let col = 0;
    for (let i = 0; i < line.text.length; i++) {
        const chW = stringWidth(line.text[i]);
        if (col + chW > displayCol) return line.startIdx + i;
        col += chW;
    }
    return line.endIdx;
}

export const App: React.FC<AppProps> = ({ version, iconData }) => {
    const { exit } = useApp();
    const { stdout } = useStdout();
    const [termWidth, setTermWidth] = useState(stdout?.columns || 80);
    const [termHeight, setTermHeight] = useState(stdout?.rows || 24);
    const [themeIndex, setThemeIndex] = useState(0);
    const [overlay, setOverlay] = useState<Overlay>('none');
    const [inputValue, setInputValue] = useState('');
    const [cursorPos, setCursorPos] = useState(0);
    const [scrollOffset, setScrollOffset] = useState(0);
    const [currentModel, setCurrentModel] = useState('');
    const [ctrlCHint, setCtrlCHint] = useState(false);
    const [escHint, setEscHint] = useState(false);
    const [historyIndex, setHistoryIndex] = useState(-1);
    const [attachedImages, setAttachedImages] = useState<ImageAttachment[]>([]);
    const historyDraftRef = useRef('');
    const ctrlCCount = useRef(0);
    const ctrlCTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
    const escCount = useRef(0);
    const escTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
    /** Bracketed paste detection — suppress useInput during paste */
    const isPasting = useRef(false);
    const pasteBuf = useRef('');

    const theme: Theme = themes[themeNames[themeIndex]];
    const {
        messages,
        isGenerating,
        currentThreadId,
        tokenCount,
        progress,
        pendingCount,
        pendingMessages: pendingTexts,
        sendMessage,
        cancelGeneration,
        // popPendingMessage,
        getInputHistory,
        loadThread,
        clearMessages,
        setModel,
        isConnected,
    } = useChat();
    const { models, defaultModel } = useModels(isConnected);
    const { threads, refresh: refreshThreads } = useThreads();

    // Terminal resize
    useEffect(() => {
        const onResize = () => {
            if (stdout) {
                setTermWidth(stdout.columns);
                setTermHeight(stdout.rows);
            }
        };
        stdout?.on('resize', onResize);
        return () => {
            stdout?.off('resize', onResize);
        };
    }, [stdout]);

    // Set default model from settings
    useEffect(() => {
        if (!currentModel && defaultModel) setCurrentModel(defaultModel);
    }, [defaultModel, currentModel]);

    // Computed layout values (needed before useInput)
    const width = Math.min(termWidth, 120);
    const maxInputVis = Math.max(width - 6, 10);

    const handleSubmit = useCallback(
        (value: string, images?: ImageAttachment[]) => {
            if (!value.trim() && (!images || images.length === 0)) return;
            sendMessage(value.trim(), images && images.length > 0 ? images : undefined);
            setInputValue('');
            setCursorPos(0);
            setScrollOffset(0);
            setAttachedImages([]);
        },
        [sendMessage]
    );

    // -- Raw stdin handler: Ctrl+/ (0x1F), bracketed paste, Alt+Enter --
    const { internal_eventEmitter } = useStdin() as ReturnType<typeof useStdin> & { internal_eventEmitter: import('events').EventEmitter };

    /** Insert text at cursor position (used by paste handler).
     *  Uses a ref to avoid stale closure on cursorPos. */
    const cursorPosRef = useRef(cursorPos);
    cursorPosRef.current = cursorPos;

    const insertTextAtCursor = useCallback((text: string) => {
        const cp = cursorPosRef.current;
        setInputValue(v => v.slice(0, cp) + text + v.slice(cp));
        setCursorPos(cp + text.length);
        setHistoryIndex(-1);
    }, []);

    useEffect(() => {
        if (!internal_eventEmitter) return;
        const onInput = (data: Buffer) => {
            const str = data.toString('utf8');

            // Ctrl+/ (0x1F) — toggle help
            if (data.length === 1 && data[0] === 0x1f) {
                setOverlay(prev => (prev === 'help' ? 'none' : prev === 'none' ? 'help' : prev));
                return;
            }

            // ── Bracketed paste detection ──
            // Terminal sends \x1b[200~ ... \x1b[201~ around pasted content.
            // We buffer the content and insert it at once to avoid Enter-triggered submit.
            if (str.includes('\x1b[200~')) {
                isPasting.current = true;
                pasteBuf.current = '';
                const afterStart = str.split('\x1b[200~')[1] || '';
                if (afterStart.includes('\x1b[201~')) {
                    // Start and end in same chunk
                    const content = afterStart.split('\x1b[201~')[0];
                    isPasting.current = false;
                    if (content) insertTextAtCursor(content);
                } else {
                    pasteBuf.current += afterStart;
                }
                return;
            }
            if (isPasting.current) {
                if (str.includes('\x1b[201~')) {
                    const content = pasteBuf.current + str.split('\x1b[201~')[0];
                    isPasting.current = false;
                    pasteBuf.current = '';
                    if (content) insertTextAtCursor(content);
                } else {
                    pasteBuf.current += str;
                }
                return;
            }
        };
        internal_eventEmitter.on('input', onInput);
        return () => {
            internal_eventEmitter.off('input', onInput);
        };
    }, [internal_eventEmitter, insertTextAtCursor]);

    // -- Helper: set input and move cursor to end --
    const setInputAndCursorEnd = useCallback((text: string) => {
        setInputValue(text);
        setCursorPos(text.length);
    }, []);

    // -- Word boundary helpers (Emacs-style) --
    const wordBackward = (s: string, pos: number): number => {
        let p = pos;
        while (p > 0 && /\s/.test(s[p - 1])) p--; // skip trailing whitespace
        while (p > 0 && /\S/.test(s[p - 1])) p--; // skip word chars
        return p;
    };
    const wordForward = (s: string, pos: number): number => {
        let p = pos;
        while (p < s.length && /\S/.test(s[p])) p++; // skip word chars
        while (p < s.length && /\s/.test(s[p])) p++; // skip trailing whitespace
        return p;
    };

    // -- Keyboard --
    useInput((input, key) => {
        // Suppress all useInput during bracketed paste (handled by raw listener)
        if (isPasting.current) return;

        // Esc closes any overlay
        if (key.escape && overlay !== 'none') {
            setOverlay('none');
            return;
        }
        if (overlay !== 'none') return;

        // Ctrl+M arrives as key.return + key.ctrl — handle return BEFORE ctrl block
        if (key.return) {
            // Alt+Enter: insert newline
            if (key.meta) {
                setInputValue(v => v.slice(0, cursorPos) + '\n' + v.slice(cursorPos));
                setCursorPos(p => p + 1);
                setHistoryIndex(-1);
                return;
            }
            if (inputValue.trim() || attachedImages.length > 0) handleSubmit(inputValue, attachedImages);
            setHistoryIndex(-1);
            return;
        }

        if (key.ctrl) {
            switch (input) {
                case 'c':
                    if (isGenerating) {
                        cancelGeneration();
                    } else {
                        ctrlCCount.current++;
                        if (ctrlCCount.current >= 2) {
                            exit();
                            return;
                        }
                        setCtrlCHint(true);
                        if (ctrlCTimer.current) clearTimeout(ctrlCTimer.current);
                        ctrlCTimer.current = setTimeout(() => {
                            ctrlCCount.current = 0;
                            setCtrlCHint(false);
                        }, 2000);
                    }
                    return;
                case 'v': {
                    // Paste from clipboard: image first, then text fallback
                    const imgResult = getClipboardImage();
                    if (imgResult) {
                        const ext = imgResult.mediaType === 'image/jpeg' ? 'jpg' : 'png';
                        setAttachedImages(prev => [
                            ...prev,
                            { data: imgResult.data.toString('base64'), mediaType: imgResult.mediaType, filename: `clipboard.${ext}` },
                        ]);
                    } else {
                        const clipText = getClipboardText();
                        if (clipText) {
                            setInputValue(v => v.slice(0, cursorPos) + clipText + v.slice(cursorPos));
                            setCursorPos(p => p + clipText.length);
                            setHistoryIndex(-1);
                        }
                    }
                    return;
                }
                case 'x':
                    // Remove last attached image
                    if (attachedImages.length > 0) {
                        setAttachedImages(prev => prev.slice(0, -1));
                    }
                    return;
                case 'n': {
                    // Emacs: Ctrl+N = down (same as downArrow history navigation)
                    if (historyIndex > 0) {
                        const history = getInputHistory();
                        const newIdx = historyIndex - 1;
                        const entry = history[history.length - 1 - newIdx];
                        setHistoryIndex(newIdx);
                        setInputAndCursorEnd(entry);
                    } else if (historyIndex === 0) {
                        setHistoryIndex(-1);
                        setInputAndCursorEnd(historyDraftRef.current);
                    }
                    return;
                }
                case 'p': {
                    // Emacs: Ctrl+P = up (same as upArrow history navigation)
                    const history = getInputHistory();
                    if (history.length === 0) return;
                    if (historyIndex === -1) {
                        historyDraftRef.current = inputValue;
                        const newIdx = 0;
                        const entry = history[history.length - 1 - newIdx];
                        setHistoryIndex(newIdx);
                        setInputAndCursorEnd(entry);
                    } else if (historyIndex < history.length - 1) {
                        const newIdx = historyIndex + 1;
                        const entry = history[history.length - 1 - newIdx];
                        setHistoryIndex(newIdx);
                        setInputAndCursorEnd(entry);
                    }
                    return;
                }
                case 's':
                    refreshThreads();
                    setOverlay('session');
                    return;
                case 'o':
                    setOverlay('model');
                    return;
                case 't':
                    setThemeIndex(i => (i + 1) % themeNames.length);
                    return;
                case 'l':
                    clearMessages();
                    return;
                // Emacs keybindings
                case 'a':
                    setCursorPos(0);
                    return;
                case 'e':
                    setCursorPos(inputValue.length);
                    return;
                case 'f':
                    setCursorPos(p => Math.min(p + 1, inputValue.length));
                    return;
                case 'b':
                    setCursorPos(p => Math.max(p - 1, 0));
                    return;
                case 'k': // Kill from cursor to end
                    setInputValue(v => v.slice(0, cursorPos));
                    return;
                case 'u': // Kill from start to cursor
                    setInputValue(v => v.slice(cursorPos));
                    setCursorPos(0);
                    return;
                case 'w': {
                    // Delete word before cursor
                    const before = inputValue.slice(0, cursorPos);
                    const trimmed = before.replace(/\s+$/, '');
                    const newBefore = trimmed.replace(/\S+$/, '');
                    setInputValue(newBefore + inputValue.slice(cursorPos));
                    setCursorPos(newBefore.length);
                    return;
                }
                case 'd': // Delete char at cursor (like Delete key)
                    if (cursorPos < inputValue.length) {
                        setInputValue(v => v.slice(0, cursorPos) + v.slice(cursorPos + 1));
                    }
                    return;
            }
            return;
        }
        if (key.backspace || key.delete) {
            if (key.meta) {
                // Alt+Backspace: delete word before cursor
                const start = wordBackward(inputValue, cursorPos);
                setInputValue(v => v.slice(0, start) + v.slice(cursorPos));
                setCursorPos(start);
            } else if (cursorPos > 0) {
                setInputValue(v => v.slice(0, cursorPos - 1) + v.slice(cursorPos));
                setCursorPos(p => p - 1);
            }
            return;
        }
        if (key.escape) {
            // Double-ESC cancels generation
            if (isGenerating) {
                escCount.current++;
                if (escCount.current >= 2) {
                    cancelGeneration();
                    escCount.current = 0;
                    setEscHint(false);
                    if (escTimer.current) clearTimeout(escTimer.current);
                } else {
                    setEscHint(true);
                    if (escTimer.current) clearTimeout(escTimer.current);
                    escTimer.current = setTimeout(() => {
                        escCount.current = 0;
                        setEscHint(false);
                    }, 1500);
                }
            }
            return;
        }

        // -- Up/Down: multi-line navigation OR history --
        if (key.upArrow) {
            const vLines = computeVisualLines(inputValue, maxInputVis);
            const { row, charOff } = flatToVisual(vLines, Math.min(cursorPos, inputValue.length));
            const displayCol = inputValue ? stringWidth(vLines[row].text.slice(0, charOff)) : 0;

            if (row > 0) {
                // Move cursor up one visual line
                setCursorPos(visualToFlat(vLines, row - 1, displayCol));
                return;
            }
            // On first line — do history navigation
            const history = getInputHistory();
            if (history.length === 0) return;
            if (historyIndex === -1) {
                historyDraftRef.current = inputValue;
                const newIdx = 0;
                const entry = history[history.length - 1 - newIdx];
                setHistoryIndex(newIdx);
                setInputAndCursorEnd(entry);
            } else if (historyIndex < history.length - 1) {
                const newIdx = historyIndex + 1;
                const entry = history[history.length - 1 - newIdx];
                setHistoryIndex(newIdx);
                setInputAndCursorEnd(entry);
            }
            return;
        }
        if (key.downArrow) {
            const vLines = computeVisualLines(inputValue, maxInputVis);
            const { row, charOff } = flatToVisual(vLines, Math.min(cursorPos, inputValue.length));
            const displayCol = inputValue ? stringWidth(vLines[row].text.slice(0, charOff)) : 0;

            if (row < vLines.length - 1) {
                // Move cursor down one visual line
                setCursorPos(visualToFlat(vLines, row + 1, displayCol));
                return;
            }
            // On last line — do history navigation
            if (historyIndex > 0) {
                const history = getInputHistory();
                const newIdx = historyIndex - 1;
                const entry = history[history.length - 1 - newIdx];
                setHistoryIndex(newIdx);
                setInputAndCursorEnd(entry);
            } else if (historyIndex === 0) {
                setHistoryIndex(-1);
                setInputAndCursorEnd(historyDraftRef.current);
            }
            return;
        }

        if (key.leftArrow) {
            setCursorPos(p => Math.max(p - 1, 0));
            return;
        }
        if (key.rightArrow) {
            setCursorPos(p => Math.min(p + 1, inputValue.length));
            return;
        }
        if (key.pageUp) {
            setScrollOffset(o => Math.min(o + 5, Math.max(0, messages.length - 3)));
            return;
        }
        if (key.pageDown) {
            setScrollOffset(o => Math.max(0, o - 5));
            return;
        }
        if (key.tab) return;

        // -- Alt (Meta) keybindings — word-level movement & editing --
        if (key.meta && input) {
            switch (input) {
                case 'b': // Alt+B: move cursor back one word
                    setCursorPos(wordBackward(inputValue, cursorPos));
                    return;
                case 'f': // Alt+F: move cursor forward one word
                    setCursorPos(wordForward(inputValue, cursorPos));
                    return;
                case 'd': {
                    // Alt+D: delete word after cursor
                    const end = wordForward(inputValue, cursorPos);
                    setInputValue(v => v.slice(0, cursorPos) + v.slice(end));
                    return;
                }
            }
            return; // Swallow other Alt combos
        }

        if (input && !key.meta) {
            setInputValue(v => v.slice(0, cursorPos) + input + v.slice(cursorPos));
            setCursorPos(p => p + input.length);
            setHistoryIndex(-1);
        }
    });

    // -- Computed --
    // (width and maxInputVis are computed above, before useInput)
    const chatMessages = messages.filter(m => !m.isPending);
    const threadTitle = threads.find(t => t.id === currentThreadId)?.title;
    const modelDisplay = currentModel ? currentModel.replace(/^[^:]+:/, '') : 'no model';

    // -- Multi-line input rendering --
    const promptChar = isGenerating ? chalk.hex(theme.yellow)('>') : chalk.hex(theme.mauve)('>');

    const inputVisualLines = useMemo(() => computeVisualLines(inputValue, maxInputVis), [inputValue, maxInputVis]);
    const visibleInputLineCount = Math.min(inputVisualLines.length, MAX_INPUT_LINES);
    const hasImageIndicator = attachedImages.length > 0 ? 1 : 0;
    const chatHeight = Math.max(5, termHeight - 4 - visibleInputLineCount - Math.min(pendingCount, 3) - hasImageIndicator);

    // Build rendered input lines with cursor
    const inputRendered: string[] = useMemo(() => {
        const textColor = chalk.hex(theme.text);
        const cursorStyle = chalk.inverse;

        if (!inputValue && attachedImages.length === 0) {
            const placeholder = isGenerating ? 'type to queue a message...' : 'type a message...';
            return [`${promptChar} ${chalk.hex(theme.overlay)(placeholder)}`];
        }
        if (!inputValue && attachedImages.length > 0) {
            return [`${promptChar} ${chalk.hex(theme.overlay)('_')}`];
        }

        const cp = Math.min(cursorPos, inputValue.length);
        const { row: cursorRow, charOff: cursorCharOff } = flatToVisual(inputVisualLines, cp);

        // Viewport scrolling for tall input
        let visStart = 0;
        if (inputVisualLines.length > MAX_INPUT_LINES) {
            visStart = Math.max(0, cursorRow - Math.floor(MAX_INPUT_LINES / 2));
            visStart = Math.min(visStart, inputVisualLines.length - MAX_INPUT_LINES);
        }
        const visEnd = Math.min(visStart + MAX_INPUT_LINES, inputVisualLines.length);

        const lines: string[] = [];
        for (let li = visStart; li < visEnd; li++) {
            const vLine = inputVisualLines[li];
            const isFirst = li === 0;
            const prompt = isFirst ? `${promptChar} ` : '  ';

            if (li === cursorRow) {
                // Render cursor on this line
                const before = vLine.text.slice(0, cursorCharOff);
                const atCursor = vLine.text[cursorCharOff];
                const after = atCursor ? vLine.text.slice(cursorCharOff + 1) : '';
                const cursorChar = atCursor ? cursorStyle(atCursor) : chalk.hex(theme.overlay)('_');
                lines.push(`${prompt}${textColor(before)}${cursorChar}${textColor(after)}`);
            } else {
                lines.push(`${prompt}${textColor(vLine.text)}`);
            }
        }

        // Scroll indicators
        if (visStart > 0) {
            lines[0] = lines[0] + chalk.hex(theme.overlay)(' ↑');
        }
        if (visEnd < inputVisualLines.length) {
            lines[lines.length - 1] = lines[lines.length - 1] + chalk.hex(theme.overlay)(' ↓');
        }

        return lines;
    }, [inputValue, cursorPos, inputVisualLines, promptChar, theme, isGenerating, attachedImages.length]);

    // -- Progress line --
    const progressLine = renderProgress(progress, theme);

    const sep = chalk.hex(theme.overlay)('-'.repeat(width));

    // -- Overlays --
    const renderOverlay = () => {
        if (overlay === 'model') {
            return (
                <ModelSelector
                    models={models}
                    currentModel={currentModel}
                    theme={theme}
                    width={width - 2}
                    onSelect={model => {
                        const modelId = `${model.providerId}:${model.id}`;
                        setCurrentModel(modelId);
                        setModel(modelId);
                        setOverlay('none');
                    }}
                    onClose={() => setOverlay('none')}
                />
            );
        }
        if (overlay === 'session') {
            return (
                <SessionPicker
                    threads={threads}
                    currentThreadId={currentThreadId}
                    theme={theme}
                    width={width - 2}
                    onSelect={thread => {
                        loadThread(thread.id);
                        setOverlay('none');
                    }}
                    onClose={() => setOverlay('none')}
                />
            );
        }
        if (overlay === 'help') {
            return <HelpDialog theme={theme} width={width - 2} onClose={() => setOverlay('none')} />;
        }
        return null;
    };

    return (
        <Box flexDirection="column" width={width}>
            {/* Header */}
            <Header theme={theme} modelName={modelDisplay} tokenCount={tokenCount} isConnected={isConnected} width={width} />

            {/* Main content area */}
            {overlay !== 'none' ? (
                <Box flexDirection="column" paddingLeft={1}>
                    {renderOverlay()}
                </Box>
            ) : (
                <ChatView
                    messages={chatMessages}
                    theme={theme}
                    width={width}
                    height={chatHeight}
                    scrollOffset={scrollOffset}
                    version={version}
                    modelName={modelDisplay}
                    isConnected={isConnected}
                    iconData={iconData}
                    suppressIcon={false}
                />
            )}

            {/* Progress indicators (memory, skills, tools) */}
            {progressLine && <Text> {progressLine}</Text>}

            {/* Separator */}
            <Text>{sep}</Text>

            {/* Queued messages (above input, like GUI chat apps) */}
            {pendingTexts.length > 0 && (
                <Box flexDirection="column">
                    {pendingTexts.map((text, i) => (
                        <Text key={i}>
                            {' '}
                            {chalk.hex(theme.yellow)('>')} {chalk.hex(theme.yellow).dim(text.length > width - 8 ? text.slice(0, width - 11) + '...' : text)}{' '}
                            {chalk.hex(theme.overlay).dim(`[queued${i === pendingTexts.length - 1 ? ' - up to edit' : ''}]`)}
                        </Text>
                    ))}
                </Box>
            )}

            {/* Image attachment indicator */}
            {attachedImages.length > 0 && (
                <Text>
                    {' '}
                    {chalk.hex(theme.blue)(
                        `\u{1F4CE} ${attachedImages.length} image${attachedImages.length > 1 ? 's' : ''} (${attachedImages.reduce((sum, img) => sum + Math.round((img.data.length * 3) / 4 / 1024), 0)}KB)`
                    )}
                    {chalk.hex(theme.overlay)(' Ctrl+X remove')}
                </Text>
            )}

            {/* Input (multi-line wrapped) */}
            {inputRendered.map((line, i) => (
                <Text key={i}> {line}</Text>
            ))}

            {/* Ctrl+C hint */}
            {ctrlCHint && <Text> {chalk.hex(theme.yellow)('press ctrl+c again to quit')}</Text>}

            {/* ESC hint */}
            {escHint && <Text> {chalk.hex(theme.yellow)('press esc again to stop generation')}</Text>}

            {/* Status Bar */}
            <StatusBar theme={theme} width={width} threadTitle={threadTitle} tokenCount={tokenCount} modelName={currentModel} />
        </Box>
    );
};
