import { randomUUID } from 'node:crypto';
import { requireSVG } from './icon';
import type { Disposable } from './types';
import { addPluginUIHelloProvider, sendToPluginUIHost, setPluginUIPanelReceiver } from './uiHost';

// ============================================================================
// Plugin Panels
//
// A plugin's own page: HTML the client shows in a tab of its side dock. The
// page talks to the plugin through `alma.postMessage` / `alma.onMessage`,
// which the client puts into it (Discord: fan).
// ============================================================================

export interface PluginPanelOptions {
    id: string;
    title: string;
    /** SVG markup; `currentColor` follows the theme. */
    icon?: string;
    /** A full document, or a fragment that goes in the body. */
    html?: string;
}

export interface PluginPanelState {
    id: string;
    pluginId: string;
    title: string;
    icon?: string;
    html: string;
    /** Another for each createPanel, so a client tells a panel made anew from one it shows already. */
    instance: string;
}

export interface PluginPanel extends Disposable {
    title: string;
    icon?: string;
    /** Setting it loads the page again; to update a page in place, use postMessage. */
    html: string;
    show(): void;
    hide(): void;
    /** Show it, or close it when it is the one on screen. */
    toggle(): void;
    /** Send the page a message (any JSON value). False when no app is connected. */
    postMessage(message: unknown): boolean;
    /** Take the messages the page posts. */
    onMessage(handler: (message: any) => unknown): Disposable;
}

interface Entry {
    state: PluginPanelState;
    handlers: Set<(message: any) => unknown>;
}

class PluginPanelManager {
    private panels: Map<string, Entry> = new Map();
    private pending = false;

    createPanel(pluginId: string, options: PluginPanelOptions): PluginPanel {
        if (!options?.id || typeof options.id !== 'string') throw new Error('createPanel needs an id');
        if (options.icon) requireSVG('createPanel', options.icon);
        const id = `${pluginId}:${options.id}`;
        const entry: Entry = {
            state: { id, pluginId, title: options.title || options.id, icon: options.icon, html: options.html ?? '', instance: randomUUID() },
            handlers: new Set(),
        };
        const { state, handlers } = entry;
        this.panels.set(id, entry);
        this.changed();

        // A panel disposed, or replaced by a later one with its id, does nothing.
        const live = () => this.panels.get(id) === entry;
        const send = (type: string, data: Record<string, unknown> = {}): boolean => {
            if (!live()) return false;
            this.flush();
            return sendToPluginUIHost(type, { id, ...data });
        };
        const set = <K extends 'title' | 'icon' | 'html'>(key: K, value: PluginPanelState[K]) => {
            if (state[key] === value) return;
            state[key] = value;
            if (live()) this.changed();
        };

        return {
            get title() {
                return state.title;
            },
            set title(value: string) {
                set('title', value);
            },
            get icon() {
                return state.icon;
            },
            set icon(value: string | undefined) {
                if (value) requireSVG('a panel', value);
                set('icon', value);
            },
            get html() {
                return state.html;
            },
            set html(value: string) {
                set('html', value);
            },
            show: () => void send('plugin_panel_show'),
            hide: () => void send('plugin_panel_hide'),
            toggle: () => void send('plugin_panel_show', { toggle: true }),
            postMessage: message => send('plugin_panel_message', { message: message ?? null }),
            onMessage: handler => {
                handlers.add(handler);
                return { dispose: () => void handlers.delete(handler) };
            },
            dispose: () => {
                handlers.clear();
                if (!live()) return;
                this.panels.delete(id);
                this.changed();
            },
        };
    }

    getPanels(): PluginPanelState[] {
        return Array.from(this.panels.values(), e => e.state);
    }

    /** A message a panel's page posted; false for a panel that is gone. */
    receive(id: string, message: unknown): boolean {
        const entry = this.panels.get(id);
        if (!entry) return false;
        const failed = (error: unknown) => console.error(`[PluginPanel] ${id} onMessage handler failed:`, error);
        for (const handler of [...entry.handlers]) {
            try {
                Promise.resolve(handler(message)).catch(failed);
            } catch (error) {
                failed(error);
            }
        }
        return true;
    }

    /** Remove all panels of a plugin */
    removePluginPanels(pluginId: string): void {
        let removed = false;
        for (const [id, entry] of this.panels) {
            if (entry.state.pluginId !== pluginId) continue;
            entry.handlers.clear();
            this.panels.delete(id);
            removed = true;
        }
        if (removed) this.changed();
    }

    // The list carries every page, so changes made together go as one frame.
    private changed(): void {
        if (this.pending) return;
        this.pending = true;
        queueMicrotask(() => this.flush());
    }

    private flush(): void {
        if (!this.pending) return;
        this.pending = false;
        sendToPluginUIHost('plugin_panels_update', { panels: this.getPanels() });
    }
}

export const pluginPanelManager = new PluginPanelManager();

addPluginUIHelloProvider(() => [{ type: 'plugin_panels_update', data: { panels: pluginPanelManager.getPanels() } }]);
setPluginUIPanelReceiver((id, message) => pluginPanelManager.receive(id, message));
