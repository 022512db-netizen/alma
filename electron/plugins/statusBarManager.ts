import { BrowserWindow, ipcMain } from '../headless/electron-shim';
import { currentHookThread } from './hooks';
import type { Disposable } from './types';
import { addPluginUIHelloProvider, sendToPluginUIHost } from './uiHost';

// ============================================================================
// Status Bar Item Types
// ============================================================================

export interface StatusBarItemOptions {
    id: string;
    alignment?: 'left' | 'right';
    priority?: number;
}

export interface StatusBarItemState {
    id: string;
    pluginId: string;
    text: string;
    tooltip?: string;
    command?: string;
    alignment: 'left' | 'right';
    priority: number;
    visible: boolean;
    /**
     * The thread the text is about: the one whose hook (thread.activated, a
     * reply) set it, none when set outside a hook. The client shows the item
     * beside that thread's conversation.
     */
    threadId?: string;
}

export interface StatusBarItem {
    text: string;
    tooltip?: string;
    command?: string;
    show(): void;
    hide(): void;
    dispose(): void;
}

// ============================================================================
// Status Bar Manager
// ============================================================================

class StatusBarManager {
    private items: Map<string, StatusBarItemState> = new Map();
    private itemCounter = 0;

    /**
     * Create a new status bar item
     */
    createItem(pluginId: string, options: StatusBarItemOptions): StatusBarItem & Disposable {
        const itemId = options.id || `statusbar-${pluginId}-${++this.itemCounter}`;
        const fullId = `${pluginId}:${itemId}`;

        const state: StatusBarItemState = {
            id: fullId,
            pluginId,
            text: '',
            tooltip: undefined,
            command: undefined,
            alignment: options.alignment || 'right',
            priority: options.priority || 0,
            visible: false,
        };

        this.items.set(fullId, state);

        const item: StatusBarItem & Disposable = {
            get text() {
                return state.text;
            },
            set text(value: string) {
                state.text = value;
                state.threadId = currentHookThread();
                statusBarManager.broadcastUpdate();
            },
            get tooltip() {
                return state.tooltip;
            },
            set tooltip(value: string | undefined) {
                state.tooltip = value;
                statusBarManager.broadcastUpdate();
            },
            get command() {
                return state.command;
            },
            set command(value: string | undefined) {
                state.command = value;
                statusBarManager.broadcastUpdate();
            },
            show: () => {
                state.visible = true;
                this.broadcastUpdate();
            },
            hide: () => {
                state.visible = false;
                this.broadcastUpdate();
            },
            dispose: () => {
                this.items.delete(fullId);
                this.broadcastUpdate();
            },
        };

        return item;
    }

    /**
     * Get all visible status bar items
     */
    getVisibleItems(): StatusBarItemState[] {
        return Array.from(this.items.values())
            .filter(item => item.visible)
            .sort((a, b) => {
                // Sort by alignment first (left before right)
                if (a.alignment !== b.alignment) {
                    return a.alignment === 'left' ? -1 : 1;
                }
                // Then by priority (higher priority first)
                return b.priority - a.priority;
            });
    }

    /**
     * Get all status bar items (for debugging)
     */
    getAllItems(): StatusBarItemState[] {
        return Array.from(this.items.values());
    }

    /**
     * Remove all items for a plugin
     */
    removePluginItems(pluginId: string): void {
        for (const [id, item] of this.items.entries()) {
            if (item.pluginId === pluginId) {
                this.items.delete(id);
            }
        }
        this.broadcastUpdate();
    }

    /**
     * Broadcast status bar update to all windows
     */
    broadcastUpdate(): void {
        const items = this.getVisibleItems();
        const windows = BrowserWindow.getAllWindows();

        for (const win of windows) {
            if (!win.isDestroyed()) {
                win.webContents.send('plugin-statusbar-update', { items });
            }
        }
        // The native client (alma-server's /ws/plugins host channel).
        sendToPluginUIHost('plugin_statusbar_update', { items });
    }

    /**
     * Clear all items
     */
    clear(): void {
        this.items.clear();
        this.broadcastUpdate();
    }
}

// Singleton instance
export const statusBarManager = new StatusBarManager();

addPluginUIHelloProvider(() => [{ type: 'plugin_statusbar_update', data: { items: statusBarManager.getVisibleItems() } }]);

// Command executor callback - set by pluginManager
let commandExecutor: ((pluginId: string, command: string) => Promise<void>) | null = null;

export function setStatusBarCommandExecutor(executor: (pluginId: string, command: string) => Promise<void>): void {
    commandExecutor = executor;
}

/** Run a status bar item's command, as the renderer's click does (POST /api/plugins/statusbar/execute). */
export async function executeStatusBarCommand(pluginId: string, command: string): Promise<boolean> {
    if (!commandExecutor) return false;
    await commandExecutor(pluginId, command);
    return true;
}

// Register IPC handler for getting current status bar state
if (typeof ipcMain?.handle === 'function') {
    ipcMain.handle('plugin-statusbar-get-state', () => {
        return { items: statusBarManager.getVisibleItems() };
    });
}

// Register IPC handler for executing status bar commands
if (typeof ipcMain?.handle === 'function') {
    ipcMain.handle('plugin-statusbar-execute-command', async (_event, pluginId: string, command: string) => {
        if (commandExecutor) {
            await commandExecutor(pluginId, command);
        } else {
            console.error('[StatusBar] No command executor set');
        }
    });
}
