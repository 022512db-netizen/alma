import { memo, useRef, useEffect, useCallback, useState } from 'react';
import { Terminal as XTerm } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { WebLinksAddon } from '@xterm/addon-web-links';
import { Unicode11Addon } from '@xterm/addon-unicode11';
import { Plus, X, RefreshCw } from 'lucide-react';
import { useTheme, useSettings } from '@/hooks';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { Button } from '@/components/ui/button';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import '@xterm/xterm/css/xterm.css';

const TERMINAL_THEMES = {
    dark: {
        background: '#1e1e1e',
        foreground: '#d4d4d4',
        cursor: '#d4d4d4',
        cursorAccent: '#1e1e1e',
        selectionBackground: '#264f78',
        black: '#000000',
        red: '#cd3131',
        green: '#0dbc79',
        yellow: '#e5e510',
        blue: '#2472c8',
        magenta: '#bc3fbc',
        cyan: '#11a8cd',
        white: '#e5e5e5',
        brightBlack: '#666666',
        brightRed: '#f14c4c',
        brightGreen: '#23d18b',
        brightYellow: '#f5f543',
        brightBlue: '#3b8eea',
        brightMagenta: '#d670d6',
        brightCyan: '#29b8db',
        brightWhite: '#ffffff',
    },
    light: {
        background: '#ffffff',
        foreground: '#383a42',
        cursor: '#383a42',
        cursorAccent: '#ffffff',
        selectionBackground: '#add6ff',
        black: '#000000',
        red: '#e45649',
        green: '#50a14f',
        yellow: '#c18401',
        blue: '#4078f2',
        magenta: '#a626a4',
        cyan: '#0184bc',
        white: '#383a42',
        brightBlack: '#4f525e',
        brightRed: '#e06c75',
        brightGreen: '#98c379',
        brightYellow: '#d19a66',
        brightBlue: '#61afef',
        brightMagenta: '#c678dd',
        brightCyan: '#56b6c2',
        brightWhite: '#ffffff',
    },
};

interface TerminalContainerProps {
    isVisible?: boolean;
}

export const TerminalContainer = memo(function TerminalContainer({ isVisible = true }: TerminalContainerProps) {
    const { terminalSessionId, createTerminal, killTerminal, workspaceId } = useArtifactWorkspaceContext();
    const { effectiveTheme } = useTheme();
    const { settings } = useSettings();
    const terminalRef = useRef<HTMLDivElement>(null);
    const xtermRef = useRef<XTerm | null>(null);
    const fitAddonRef = useRef<FitAddon | null>(null);
    const wsRef = useRef<WebSocket | null>(null);
    const [isConnected, setIsConnected] = useState(false);
    const [isConnecting, setIsConnecting] = useState(false);

    const isDark = effectiveTheme === 'dark';
    const terminalFontFamily = settings?.terminal?.fontFamily || 'Menlo, Monaco, "Courier New", monospace';
    const terminalFontSize = settings?.terminal?.fontSize || 13;

    // Create terminal instance
    const initTerminal = useCallback(() => {
        if (!terminalRef.current || xtermRef.current) return;

        const xterm = new XTerm({
            cursorBlink: true,
            fontSize: terminalFontSize,
            fontFamily: terminalFontFamily,
            theme: isDark ? TERMINAL_THEMES.dark : TERMINAL_THEMES.light,
            allowProposedApi: true,
        });

        const fitAddon = new FitAddon();
        const webLinksAddon = new WebLinksAddon();
        const unicode11Addon = new Unicode11Addon();

        xterm.loadAddon(fitAddon);
        xterm.loadAddon(webLinksAddon);
        xterm.loadAddon(unicode11Addon);

        // Enable Unicode 11 support for proper CJK character display
        xterm.unicode.activeVersion = '11';

        xterm.open(terminalRef.current);
        fitAddon.fit();

        xtermRef.current = xterm;
        fitAddonRef.current = fitAddon;
    }, [isDark, terminalFontFamily, terminalFontSize]);

    // Connect to WebSocket
    const connectWebSocket = useCallback(async (sessionId: string) => {
        if (wsRef.current) {
            wsRef.current.close();
        }

        setIsConnecting(true);
        const wsBaseUrl = await workspaceApiClient.getWsBaseUrl();
        const ws = new WebSocket(`${wsBaseUrl}/ws/terminal/${sessionId}`);

        ws.onopen = () => {
            setIsConnected(true);
            setIsConnecting(false);

            // Send initial resize
            if (xtermRef.current && fitAddonRef.current) {
                fitAddonRef.current.fit();
                ws.send(
                    JSON.stringify({
                        type: 'resize',
                        cols: xtermRef.current.cols,
                        rows: xtermRef.current.rows,
                    })
                );
            }
        };

        ws.onmessage = event => {
            const data = JSON.parse(event.data);
            if (data.type === 'terminal_output' && xtermRef.current) {
                xtermRef.current.write(data.data);
            } else if (data.type === 'terminal_exit') {
                setIsConnected(false);
                if (xtermRef.current) {
                    xtermRef.current.write('\r\n\x1b[90mTerminal process exited.\x1b[0m\r\n');
                }
            } else if (data.type === 'terminal_killed') {
                setIsConnected(false);
            }
        };

        ws.onerror = error => {
            console.error('Terminal WebSocket error:', error);
            setIsConnected(false);
            setIsConnecting(false);
        };

        ws.onclose = () => {
            setIsConnected(false);
            setIsConnecting(false);
        };

        wsRef.current = ws;

        // Handle terminal input
        if (xtermRef.current) {
            xtermRef.current.onData(data => {
                if (ws.readyState === WebSocket.OPEN) {
                    ws.send(JSON.stringify({ type: 'input', data }));
                }
            });
        }
    }, []);

    // Initialize terminal on mount
    useEffect(() => {
        initTerminal();

        return () => {
            if (xtermRef.current) {
                xtermRef.current.dispose();
                xtermRef.current = null;
            }
            if (wsRef.current) {
                wsRef.current.close();
                wsRef.current = null;
            }
        };
    }, [initTerminal]);

    // Connect WebSocket when session ID changes
    useEffect(() => {
        if (terminalSessionId && xtermRef.current) {
            connectWebSocket(terminalSessionId);
        }
    }, [terminalSessionId, connectWebSocket]);

    // Update theme when it changes
    useEffect(() => {
        if (xtermRef.current) {
            xtermRef.current.options.theme = isDark ? TERMINAL_THEMES.dark : TERMINAL_THEMES.light;
        }
    }, [isDark]);

    // Update font settings when they change
    useEffect(() => {
        if (xtermRef.current) {
            xtermRef.current.options.fontFamily = terminalFontFamily;
            xtermRef.current.options.fontSize = terminalFontSize;
            // Refit after font change
            if (fitAddonRef.current) {
                fitAddonRef.current.fit();
            }
        }
    }, [terminalFontFamily, terminalFontSize]);

    // Refit terminal and focus when visibility changes
    useEffect(() => {
        if (isVisible && fitAddonRef.current && xtermRef.current) {
            // Small delay to ensure container dimensions are settled
            const timer = setTimeout(() => {
                fitAddonRef.current?.fit();
                // Send resize to server
                if (wsRef.current?.readyState === WebSocket.OPEN && xtermRef.current) {
                    wsRef.current.send(
                        JSON.stringify({
                            type: 'resize',
                            cols: xtermRef.current.cols,
                            rows: xtermRef.current.rows,
                        })
                    );
                }
                // Focus terminal for immediate keyboard input
                xtermRef.current?.focus();
            }, 50);
            return () => clearTimeout(timer);
        }
    }, [isVisible]);

    // Handle resize
    useEffect(() => {
        const handleResize = () => {
            if (fitAddonRef.current && xtermRef.current) {
                fitAddonRef.current.fit();

                // Send resize to server
                if (wsRef.current?.readyState === WebSocket.OPEN) {
                    wsRef.current.send(
                        JSON.stringify({
                            type: 'resize',
                            cols: xtermRef.current.cols,
                            rows: xtermRef.current.rows,
                        })
                    );
                }
            }
        };

        window.addEventListener('resize', handleResize);

        // Also fit on interval for sidebar resize
        const resizeObserver = new ResizeObserver(() => {
            handleResize();
        });

        if (terminalRef.current) {
            resizeObserver.observe(terminalRef.current);
        }

        return () => {
            window.removeEventListener('resize', handleResize);
            resizeObserver.disconnect();
        };
    }, []);

    const handleCreateTerminal = useCallback(async () => {
        if (xtermRef.current) {
            xtermRef.current.clear();
        }
        await createTerminal();
    }, [createTerminal]);

    const handleKillTerminal = useCallback(async () => {
        if (wsRef.current) {
            wsRef.current.close();
            wsRef.current = null;
        }
        await killTerminal();
        if (xtermRef.current) {
            xtermRef.current.clear();
            xtermRef.current.write('\r\n\x1b[90mTerminal session ended.\x1b[0m\r\n');
        }
    }, [killTerminal]);

    const handleRestart = useCallback(async () => {
        await handleKillTerminal();
        await handleCreateTerminal();
    }, [handleKillTerminal, handleCreateTerminal]);

    return (
        <div className="h-full flex flex-col">
            {/* Terminal toolbar */}
            <div className="flex items-center justify-between px-2 py-1.5 border-b border-border bg-muted/30">
                <div className="flex items-center gap-1">
                    {!terminalSessionId ? (
                        <Button variant="ghost" size="sm" className="h-6 text-xs" onClick={handleCreateTerminal} disabled={!workspaceId || isConnecting}>
                            <Plus className="size-3 mr-1" />
                            New Terminal
                        </Button>
                    ) : (
                        <>
                            <span className="text-xs text-muted-foreground px-2">
                                {isConnected ? (
                                    <span className="flex items-center gap-1">
                                        <span className="size-1.5 bg-green-500 rounded-full" />
                                        Connected
                                    </span>
                                ) : isConnecting ? (
                                    'Connecting...'
                                ) : (
                                    <span className="flex items-center gap-1">
                                        <span className="size-1.5 bg-red-500 rounded-full" />
                                        Disconnected
                                    </span>
                                )}
                            </span>
                        </>
                    )}
                </div>
                {terminalSessionId && (
                    <div className="flex items-center gap-1">
                        <Button variant="ghost" size="sm" className="h-6 w-6 p-0" onClick={handleRestart} title="Restart">
                            <RefreshCw className="size-3" />
                        </Button>
                        <Button variant="ghost" size="sm" className="h-6 w-6 p-0" onClick={handleKillTerminal} title="Kill Terminal">
                            <X className="size-3" />
                        </Button>
                    </div>
                )}
            </div>

            {/* Terminal area */}
            <div className="flex-1 relative overflow-hidden p-2">
                <div ref={terminalRef} className="h-full w-full overflow-hidden" />
                {!terminalSessionId && (
                    <div className="absolute inset-0 flex items-center justify-center bg-background/80">
                        <div className="text-center text-muted-foreground">
                            <p className="text-sm mb-2">No active terminal</p>
                            <Button variant="outline" size="sm" onClick={handleCreateTerminal} disabled={!workspaceId || isConnecting}>
                                <Plus className="size-3 mr-1" />
                                Create Terminal
                            </Button>
                        </div>
                    </div>
                )}
            </div>
        </div>
    );
});
