/**
 * Alma TUI -- Main Application (OpenCode-inspired)
 *
 * Layout: header -> chat -> progress -> separator -> input -> statusbar
 *
 * Users can type and submit messages while generating.
 * They get queued as pending and sent after the current generation.
 */
import React, { useState, useCallback, useEffect, useRef } from 'react';
import { Box, Text, useApp, useInput, useStdin, useStdout } from 'ink';
import chalk from 'chalk';
import { Header } from './components/Header.js';
import { ChatView } from './components/ChatView.js';
import { StatusBar } from './components/StatusBar.js';
import { ModelSelector } from './components/ModelSelector.js';
import { SessionPicker } from './components/SessionPicker.js';
import { HelpDialog } from './components/HelpDialog.js';
import { useChat, type ProgressStatus } from './hooks/useChat.js';
import { useModels } from './hooks/useModels.js';
import { useThreads } from './hooks/useThreads.js';
import { themes, themeNames, type Theme } from './themes/index.js';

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
    const historyDraftRef = useRef('');
    const ctrlCCount = useRef(0);
    const ctrlCTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
    const escCount = useRef(0);
    const escTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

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

    const handleSubmit = useCallback(
        (value: string) => {
            if (!value.trim()) return;
            sendMessage(value.trim());
            setInputValue('');
            setCursorPos(0);
            setScrollOffset(0);
        },
        [sendMessage]
    );

    // -- Ctrl+/ (0x1F) toggle help --
    // Ink reads stdin via 'readable' + read(), then re-emits on internal_eventEmitter.
    // useInput can't parse 0x1F, so we listen on the internal emitter directly.
    const { internal_eventEmitter } = useStdin() as ReturnType<typeof useStdin> & { internal_eventEmitter: import('events').EventEmitter };
    useEffect(() => {
        if (!internal_eventEmitter) return;
        const onInput = (data: Buffer) => {
            if (data.length === 1 && data[0] === 0x1f) {
                setOverlay(prev => (prev === 'help' ? 'none' : prev === 'none' ? 'help' : prev));
            }
        };
        internal_eventEmitter.on('input', onInput);
        return () => {
            internal_eventEmitter.off('input', onInput);
        };
    }, [internal_eventEmitter]);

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
        // Esc closes any overlay
        if (key.escape && overlay !== 'none') {
            setOverlay('none');
            return;
        }
        if (overlay !== 'none') return;

        // Ctrl+M arrives as key.return + key.ctrl — handle return BEFORE ctrl block
        if (key.return) {
            if (inputValue.trim()) handleSubmit(inputValue);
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

        // -- History navigation --
        if (key.upArrow) {
            const history = getInputHistory();
            if (history.length === 0) return;
            if (historyIndex === -1) {
                // Save current input as draft, start browsing
                historyDraftRef.current = inputValue;
                const newIdx = 0; // most recent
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
            if (historyIndex > 0) {
                const history = getInputHistory();
                const newIdx = historyIndex - 1;
                const entry = history[history.length - 1 - newIdx];
                setHistoryIndex(newIdx);
                setInputAndCursorEnd(entry);
            } else if (historyIndex === 0) {
                // Restore draft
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
    const width = Math.min(termWidth, 120);
    // Filter out pending messages from main chat (they'll render above input)
    const chatMessages = messages.filter(m => !m.isPending);
    const chatHeight = Math.max(5, termHeight - 5 - Math.min(pendingCount, 3));
    const threadTitle = threads.find(t => t.id === currentThreadId)?.title;
    const modelDisplay = currentModel ? currentModel.replace(/^[^:]+:/, '') : 'no model';

    // -- Input line (cursor-aware) --
    const maxInputVis = Math.max(width - 8, 10);
    const promptChar = isGenerating ? chalk.hex(theme.yellow)('>') : chalk.hex(theme.mauve)('>');

    let inputContent: string;
    if (inputValue) {
        // Ensure cursor stays in bounds
        const cp = Math.min(cursorPos, inputValue.length);

        // Viewport: if input is wider than visible area, scroll to keep cursor visible
        let viewStart = 0;
        if (inputValue.length > maxInputVis) {
            // Keep cursor roughly centered, but at least visible
            viewStart = Math.max(0, cp - Math.floor(maxInputVis / 2));
            viewStart = Math.min(viewStart, inputValue.length - maxInputVis);
        }
        const viewEnd = viewStart + maxInputVis;
        const visible = inputValue.slice(viewStart, viewEnd);
        const cursorInView = cp - viewStart;

        const before = visible.slice(0, cursorInView);
        const atCursor = visible[cursorInView]; // char under cursor, or undefined if at end
        const after = atCursor ? visible.slice(cursorInView + 1) : '';

        const textColor = chalk.hex(theme.text);
        const cursorStyle = chalk.inverse; // inverse block cursor
        const cursorChar = atCursor ? cursorStyle(atCursor) : chalk.hex(theme.overlay)('_');

        const prefix = viewStart > 0 ? chalk.hex(theme.overlay)('…') : '';
        const suffix = viewEnd < inputValue.length ? chalk.hex(theme.overlay)('…') : '';

        inputContent = `${promptChar} ${prefix}${textColor(before)}${cursorChar}${textColor(after)}${suffix}`;
    } else if (isGenerating) {
        inputContent = `${promptChar} ${chalk.hex(theme.overlay)('type to queue a message...')}`;
    } else {
        inputContent = `${promptChar} ${chalk.hex(theme.overlay)('type a message...')}`;
    }

    // (pending messages now render above input separately)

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

            {/* Input */}
            <Text> {inputContent}</Text>

            {/* Ctrl+C hint */}
            {ctrlCHint && <Text> {chalk.hex(theme.yellow)('press ctrl+c again to quit')}</Text>}

            {/* ESC hint */}
            {escHint && <Text> {chalk.hex(theme.yellow)('press esc again to stop generation')}</Text>}

            {/* Status Bar */}
            <StatusBar theme={theme} width={width} threadTitle={threadTitle} tokenCount={tokenCount} modelName={currentModel} />
        </Box>
    );
};
