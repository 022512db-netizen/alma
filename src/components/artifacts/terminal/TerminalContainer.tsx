import { memo, useRef, useEffect, useCallback, useState } from 'react';
import i18n from '@/lib/i18n';
import { Terminal as XTerm } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { WebLinksAddon } from '@xterm/addon-web-links';
import { Unicode11Addon } from '@xterm/addon-unicode11';
import { Plus, X, RefreshCw } from 'lucide-react';
import { useTheme, useSettings } from '@/hooks';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { Button } from '@/components/ui/button';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import { cn } from '@/lib/utils';
import '@xterm/xterm/css/xterm.css';

/**
 * Build xterm theme by reading current CSS variables from the document.
 * Maps --syntax-* variables (from base16) to ANSI terminal colors,
 * so the terminal automatically matches any active theme (base46, custom, or plugin).
 */
function buildTerminalThemeFromCSS(isDark: boolean) {
    const style = getComputedStyle(document.documentElement);
    const get = (name: string, fallback: string): string => {
        const value = style.getPropertyValue(name).trim();
        return value || fallback;
    };

    const background = get('--background', isDark ? '#282c34' : '#ffffff');
    const foreground = get('--foreground', isDark ? '#dcdfe4' : '#1a1a1a');
    const selection = get('--syntax-selection', isDark ? '#3e4451' : '#add6ff');

    // Map --syntax-* (base16) CSS variables to ANSI terminal colors
    const red = get('--syntax-variable', isDark ? '#e06c75' : '#e45649');
    const green = get('--syntax-string', isDark ? '#98c379' : '#50a14f');
    const yellow = get('--syntax-class', isDark ? '#e5c07b' : '#c18401');
    const blue = get('--syntax-function', isDark ? '#61afef' : '#4078f2');
    const magenta = get('--syntax-keyword', isDark ? '#c678dd' : '#a626a4');
    const cyan = get('--syntax-regex', isDark ? '#56b6c2' : '#0184bc');
    const brightBlack = get('--syntax-comment', isDark ? '#5c6370' : '#a0a1a7');

    return {
        background,
        foreground,
        cursor: foreground,
        cursorAccent: background,
        selectionBackground: selection,
        black: isDark ? background : '#000000',
        red,
        green,
        yellow,
        blue,
        magenta,
        cyan,
        white: foreground,
        brightBlack,
        brightRed: red,
        brightGreen: green,
        brightYellow: yellow,
        brightBlue: blue,
        brightMagenta: magenta,
        brightCyan: cyan,
        brightWhite: isDark ? '#ffffff' : foreground,
    };
}

interface TerminalInstance {
    xterm: XTerm;
    fitAddon: FitAddon;
    ws: WebSocket | null;
    isConnected: boolean;
    isConnecting: boolean;
    /**
     * The grid the PTY runs at, from the server: the smallest any attached
     * client fits (a phone mirroring this session, say). The pane draws
     * that grid while reporting its own fit, so the server can give the
     * size back when the smaller client leaves.
     */
    sharedGrid: { cols: number; rows: number } | null;
}

/** Fits the pane, caps it at the shared grid, and returns the pane's own fit to report. */
function fitInstance(instance: TerminalInstance): { cols: number; rows: number } {
    instance.fitAddon.fit();
    const fit = { cols: instance.xterm.cols, rows: instance.xterm.rows };
    const shared = instance.sharedGrid;
    if (shared && (shared.cols < fit.cols || shared.rows < fit.rows)) {
        instance.xterm.resize(Math.min(fit.cols, shared.cols), Math.min(fit.rows, shared.rows));
    }
    return fit;
}

interface TerminalContainerProps {
    isVisible?: boolean;
}

export const TerminalContainer = memo(function TerminalContainer({ isVisible = true }: TerminalContainerProps) {
    const { terminalSessions, activeTerminalId, createTerminal, killTerminal, setActiveTerminal, workspaceId } = useArtifactWorkspaceContext();
    const { effectiveTheme } = useTheme();
    const { settings } = useSettings();
    const containerRef = useRef<HTMLDivElement>(null);
    const terminalsRef = useRef<Map<string, TerminalInstance>>(new Map());
    const [connectionStates, setConnectionStates] = useState<Map<string, { isConnected: boolean; isConnecting: boolean }>>(new Map());

    const isDark = effectiveTheme === 'dark';
    const terminalFontFamily = settings?.terminal?.fontFamily || 'Menlo, Monaco, "Courier New", monospace';
    const terminalFontSize = settings?.terminal?.fontSize || 13;
    const terminalCursorBlink = settings?.terminal?.cursorBlink ?? true;

    // Connect WebSocket for a terminal instance
    const connectWebSocket = useCallback(async (sessionId: string, instance: TerminalInstance) => {
        if (instance.ws) {
            instance.ws.close();
        }

        setConnectionStates(prev => new Map(prev).set(sessionId, { isConnected: false, isConnecting: true }));

        const wsBaseUrl = await workspaceApiClient.getWsBaseUrl();
        const ws = new WebSocket(`${wsBaseUrl}/ws/terminal/${sessionId}`);

        ws.onopen = () => {
            instance.isConnected = true;
            instance.isConnecting = false;
            setConnectionStates(prev => new Map(prev).set(sessionId, { isConnected: true, isConnecting: false }));

            // Send initial resize
            const fit = fitInstance(instance);
            ws.send(
                JSON.stringify({
                    type: 'resize',
                    cols: fit.cols,
                    rows: fit.rows,
                })
            );
        };

        ws.onmessage = event => {
            const data = JSON.parse(event.data);
            if (data.type === 'terminal_output') {
                instance.xterm.write(data.data);
            } else if (data.type === 'terminal_exit') {
                instance.isConnected = false;
                setConnectionStates(prev => new Map(prev).set(sessionId, { isConnected: false, isConnecting: false }));
                instance.xterm.write(`\r\n\x1b[90m${i18n.t('artifactsUi.terminalExited')}\x1b[0m\r\n`);
            } else if (data.type === 'terminal_killed') {
                instance.isConnected = false;
                setConnectionStates(prev => new Map(prev).set(sessionId, { isConnected: false, isConnecting: false }));
            } else if (data.type === 'terminal_resize') {
                // Not sent back: the server already has this pane's own fit.
                const cols = Number(data.cols);
                const rows = Number(data.rows);
                if (Number.isInteger(cols) && Number.isInteger(rows) && cols >= 2 && rows >= 1) {
                    instance.sharedGrid = { cols, rows };
                    if (instance.xterm.cols !== cols || instance.xterm.rows !== rows) {
                        instance.xterm.resize(cols, rows);
                    }
                }
            }
        };

        ws.onerror = () => {
            instance.isConnected = false;
            instance.isConnecting = false;
            setConnectionStates(prev => new Map(prev).set(sessionId, { isConnected: false, isConnecting: false }));
        };

        ws.onclose = () => {
            instance.isConnected = false;
            instance.isConnecting = false;
            setConnectionStates(prev => new Map(prev).set(sessionId, { isConnected: false, isConnecting: false }));
        };

        instance.ws = ws;

        // Handle terminal input
        instance.xterm.onData(data => {
            if (ws.readyState === WebSocket.OPEN) {
                ws.send(JSON.stringify({ type: 'input', data }));
            }
        });
    }, []);

    // Create terminal instance for a session
    const createTerminalInstance = useCallback(
        (sessionId: string, containerElement: HTMLDivElement) => {
            if (terminalsRef.current.has(sessionId)) return;

            const xterm = new XTerm({
                cursorBlink: terminalCursorBlink,
                fontSize: terminalFontSize,
                fontFamily: terminalFontFamily,
                theme: buildTerminalThemeFromCSS(isDark),
                allowProposedApi: true,
            });

            const fitAddon = new FitAddon();
            const webLinksAddon = new WebLinksAddon();
            const unicode11Addon = new Unicode11Addon();

            xterm.loadAddon(fitAddon);
            xterm.loadAddon(webLinksAddon);
            xterm.loadAddon(unicode11Addon);
            xterm.unicode.activeVersion = '11';

            xterm.open(containerElement);
            fitAddon.fit();

            const instance: TerminalInstance = {
                xterm,
                fitAddon,
                ws: null,
                isConnected: false,
                isConnecting: false,
                sharedGrid: null,
            };

            terminalsRef.current.set(sessionId, instance);

            // Connect WebSocket
            connectWebSocket(sessionId, instance);
        },
        [connectWebSocket, isDark, terminalFontFamily, terminalFontSize, terminalCursorBlink]
    );

    // Cleanup terminal instance
    const cleanupTerminalInstance = useCallback((sessionId: string) => {
        const instance = terminalsRef.current.get(sessionId);
        if (instance) {
            instance.ws?.close();
            instance.xterm.dispose();
            terminalsRef.current.delete(sessionId);
            setConnectionStates(prev => {
                const newMap = new Map(prev);
                newMap.delete(sessionId);
                return newMap;
            });
        }
    }, []);

    // Cleanup removed sessions
    useEffect(() => {
        const currentSessionIds = new Set(terminalSessions.map(s => s.id));
        for (const sessionId of terminalsRef.current.keys()) {
            if (!currentSessionIds.has(sessionId)) {
                cleanupTerminalInstance(sessionId);
            }
        }
    }, [terminalSessions, cleanupTerminalInstance]);

    // Update theme for all terminals when CSS variables change
    // MutationObserver covers all theme sources: base46, custom, plugin, light/dark toggle
    useEffect(() => {
        const applyTheme = () => {
            const theme = buildTerminalThemeFromCSS(isDark);
            for (const instance of terminalsRef.current.values()) {
                instance.xterm.options.theme = theme;
            }
        };

        applyTheme();

        let rafId: number;
        const observer = new MutationObserver(() => {
            cancelAnimationFrame(rafId);
            rafId = requestAnimationFrame(applyTheme);
        });

        observer.observe(document.documentElement, {
            attributes: true,
            attributeFilter: ['style', 'class'],
        });

        return () => {
            cancelAnimationFrame(rafId);
            observer.disconnect();
        };
    }, [isDark]);

    // Update font settings for all terminals
    useEffect(() => {
        for (const instance of terminalsRef.current.values()) {
            instance.xterm.options.fontFamily = terminalFontFamily;
            instance.xterm.options.fontSize = terminalFontSize;
            const fit = fitInstance(instance);
            if (instance.ws?.readyState === WebSocket.OPEN) {
                instance.ws.send(JSON.stringify({ type: 'resize', cols: fit.cols, rows: fit.rows }));
            }
        }
    }, [terminalFontFamily, terminalFontSize]);

    // Update cursor blink setting for all terminals
    useEffect(() => {
        for (const instance of terminalsRef.current.values()) {
            instance.xterm.options.cursorBlink = terminalCursorBlink;
        }
    }, [terminalCursorBlink]);

    // Fit and focus active terminal when visibility changes
    useEffect(() => {
        if (isVisible && activeTerminalId) {
            const instance = terminalsRef.current.get(activeTerminalId);
            if (instance) {
                const timer = setTimeout(() => {
                    const fit = fitInstance(instance);
                    if (instance.ws?.readyState === WebSocket.OPEN) {
                        instance.ws.send(
                            JSON.stringify({
                                type: 'resize',
                                cols: fit.cols,
                                rows: fit.rows,
                            })
                        );
                    }
                    instance.xterm.focus();
                }, 50);
                return () => clearTimeout(timer);
            }
        }
    }, [isVisible, activeTerminalId]);

    // Handle resize for all terminals
    useEffect(() => {
        const handleResize = () => {
            for (const instance of terminalsRef.current.values()) {
                const fit = fitInstance(instance);
                if (instance.ws?.readyState === WebSocket.OPEN) {
                    instance.ws.send(
                        JSON.stringify({
                            type: 'resize',
                            cols: fit.cols,
                            rows: fit.rows,
                        })
                    );
                }
            }
        };

        window.addEventListener('resize', handleResize);

        const resizeObserver = new ResizeObserver(handleResize);
        if (containerRef.current) {
            resizeObserver.observe(containerRef.current);
        }

        return () => {
            window.removeEventListener('resize', handleResize);
            resizeObserver.disconnect();
        };
    }, []);

    // Cleanup on unmount
    useEffect(() => {
        const terminals = terminalsRef.current;
        return () => {
            for (const sessionId of terminals.keys()) {
                cleanupTerminalInstance(sessionId);
            }
        };
    }, [cleanupTerminalInstance]);

    const handleCreateTerminal = useCallback(async () => {
        await createTerminal();
    }, [createTerminal]);

    const handleKillTerminal = useCallback(
        async (sessionId: string) => {
            cleanupTerminalInstance(sessionId);
            await killTerminal(sessionId);
        },
        [killTerminal, cleanupTerminalInstance]
    );

    const handleRestartTerminal = useCallback(
        async (sessionId: string) => {
            const instance = terminalsRef.current.get(sessionId);
            if (instance) {
                instance.xterm.clear();
                instance.ws?.close();
                await connectWebSocket(sessionId, instance);
            }
        },
        [connectWebSocket]
    );

    const activeSession = terminalSessions.find(s => s.id === activeTerminalId);
    const activeConnectionState = activeTerminalId ? connectionStates.get(activeTerminalId) : null;

    return (
        <div className="h-full flex flex-col">
            {/* Combined tab bar and toolbar */}
            <div className="flex items-center justify-between px-1 h-9 border-b border-border bg-muted/30">
                {/* Left: Tabs + New button */}
                <div className="flex items-center gap-0.5 overflow-x-auto flex-1 min-w-0">
                    {terminalSessions.map(session => (
                        <div
                            key={session.id}
                            className={cn(
                                'group flex items-center gap-1 px-2 py-1 text-xs rounded-md transition-colors min-w-0 max-w-[120px] cursor-pointer',
                                session.id === activeTerminalId
                                    ? 'bg-background text-foreground'
                                    : 'text-muted-foreground hover:text-foreground hover:bg-muted/50'
                            )}
                            onClick={() => setActiveTerminal(session.id)}
                        >
                            <span className="truncate">{session.name}</span>
                            <button
                                className={cn(
                                    'p-0.5 rounded hover:bg-muted transition-opacity',
                                    session.id === activeTerminalId ? 'opacity-60 hover:opacity-100' : 'opacity-0 group-hover:opacity-60 hover:!opacity-100'
                                )}
                                onClick={e => {
                                    e.stopPropagation();
                                    handleKillTerminal(session.id);
                                }}
                                title={i18n.t('artifactsUi.closeTerminal')}
                            >
                                <X className="size-3" />
                            </button>
                        </div>
                    ))}
                    <Button
                        variant="ghost"
                        size="icon"
                        className="size-6 flex-shrink-0"
                        onClick={handleCreateTerminal}
                        disabled={!workspaceId}
                        title={i18n.t('artifactsUi.newTerminal')}
                    >
                        <Plus className="size-3" />
                    </Button>
                </div>

                {/* Right: Connection status + controls */}
                {activeSession && (
                    <div className="flex items-center gap-1 flex-shrink-0 ml-2">
                        <span className="text-xs text-muted-foreground">
                            {activeConnectionState?.isConnected ? (
                                <span className="flex items-center gap-1">
                                    <span className="size-1.5 bg-green-500 rounded-full" />
                                    {i18n.t('artifactsUi.connected')}
                                </span>
                            ) : activeConnectionState?.isConnecting ? (
                                i18n.t('artifactsUi.connecting')
                            ) : (
                                <span className="flex items-center gap-1">
                                    <span className="size-1.5 bg-red-500 rounded-full" />
                                    {i18n.t('artifactsUi.disconnected')}
                                </span>
                            )}
                        </span>
                        <Button
                            variant="ghost"
                            size="icon"
                            className="size-6"
                            onClick={() => handleRestartTerminal(activeSession.id)}
                            title={i18n.t('artifactsUi.restart')}
                        >
                            <RefreshCw className="size-3" />
                        </Button>
                    </div>
                )}
            </div>

            {/* Terminal area */}
            <div ref={containerRef} className="flex-1 relative overflow-hidden" style={{ backgroundColor: 'var(--background)' }}>
                {terminalSessions.map(session => (
                    <div
                        key={session.id}
                        className={cn('absolute inset-1', session.id !== activeTerminalId && 'invisible')}
                        ref={el => {
                            if (el && !terminalsRef.current.has(session.id)) {
                                createTerminalInstance(session.id, el);
                            }
                        }}
                    />
                ))}
                {terminalSessions.length === 0 && (
                    <div className="absolute inset-0 flex items-center justify-center bg-background/80">
                        <div className="text-center text-muted-foreground">
                            <p className="text-sm mb-2">{i18n.t('artifactsUi.noActiveTerminal')}</p>
                            <Button variant="outline" size="sm" onClick={handleCreateTerminal} disabled={!workspaceId}>
                                <Plus className="size-3 mr-1" />
                                {i18n.t('artifactsUi.createTerminal')}
                            </Button>
                        </div>
                    </div>
                )}
            </div>
        </div>
    );
});
