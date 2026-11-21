import fs from 'fs';
import path from 'path';

/**
 * The chats pinned to the top of the agents list, in the order they were
 * pinned (tab ids). Kept on this computer, so every client of it (the
 * desktop, the phone) shows the same pins.
 */
export class HerdrPins {
    private tabs: string[];

    constructor(private readonly file: string) {
        this.tabs = HerdrPins.read(file);
    }

    list(): string[] {
        return [...this.tabs];
    }

    /** Pins a tab last (one already pinned keeps its place) or unpins it. */
    set(tabId: string, pinned: boolean): string[] {
        if (pinned && this.tabs.includes(tabId)) return this.list();
        if (!pinned && !this.tabs.includes(tabId)) return this.list();
        return this.save(pinned ? [...this.tabs, tabId] : this.tabs.filter(id => id !== tabId));
    }

    /** The whole list, in a new order or with tabs that are gone left out. */
    setAll(tabs: unknown[]): string[] {
        return this.save(HerdrPins.clean(tabs));
    }

    /**
     * go-bridge: the list the Go server just wrote to the file; Node keeps
     * it to send to sockets that connect.
     */
    replace(tabs: string[]): void {
        this.tabs = HerdrPins.clean(tabs);
    }

    private save(tabs: string[]): string[] {
        this.tabs = tabs;
        try {
            fs.mkdirSync(path.dirname(this.file), { recursive: true });
            fs.writeFileSync(this.file, JSON.stringify(this.tabs));
        } catch {
            /* the pins only last this run */
        }
        return this.list();
    }

    /** Strings only, each once, none empty. */
    static clean(tabs: unknown[]): string[] {
        const out: string[] = [];
        for (const t of tabs) if (typeof t === 'string' && t && !out.includes(t)) out.push(t);
        return out;
    }

    private static read(file: string): string[] {
        try {
            const v: unknown = JSON.parse(fs.readFileSync(file, 'utf8'));
            return Array.isArray(v) ? HerdrPins.clean(v) : [];
        } catch {
            return [];
        }
    }
}
