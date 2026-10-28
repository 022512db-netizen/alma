import fs from 'fs';
import path from 'path';

/**
 * Workspaces the phone asked not to be buzzed about. Kept in a file so a
 * restart doesn't bring the noise back.
 */
export class HerdrMutes {
    private ids: Set<string>;

    constructor(private readonly file: string) {
        this.ids = new Set(HerdrMutes.read(file));
    }

    has(workspaceId: string | undefined): boolean {
        return !!workspaceId && this.ids.has(workspaceId);
    }

    list(): string[] {
        return [...this.ids].sort();
    }

    set(workspaceId: string, muted: boolean): string[] {
        if (muted) this.ids.add(workspaceId);
        else this.ids.delete(workspaceId);
        try {
            fs.mkdirSync(path.dirname(this.file), { recursive: true });
            fs.writeFileSync(this.file, JSON.stringify(this.list()));
        } catch {
            /* the choice only lasts this run */
        }
        return this.list();
    }

    private static read(file: string): string[] {
        try {
            const v: unknown = JSON.parse(fs.readFileSync(file, 'utf8'));
            return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : [];
        } catch {
            return [];
        }
    }
}
