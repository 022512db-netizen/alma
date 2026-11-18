import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { buildFileTree, buildFileTreeShared, markFileTreeDirty, workspaceFileWatcher, type FileChangeEvent, type FileTreeNode } from './fileWatcher';

const dirs: string[] = [];
function tempWorkspace(files: number): string {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-fw-'));
    dirs.push(dir);
    for (let i = 0; i < files; i++) fs.writeFileSync(path.join(dir, `f${i}.txt`), 'x');
    return dir;
}

function count(nodes: FileTreeNode[]): number {
    return nodes.reduce((n, node) => n + 1 + count(node.children ?? []), 0);
}

const wait = (ms: number) => new Promise(resolve => setTimeout(resolve, ms));

afterEach(() => {
    workspaceFileWatcher.stopAll();
    for (const dir of dirs.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
});

describe('file tree under a large workspace', () => {
    it('stops at the entry budget instead of walking everything', async () => {
        const dir = tempWorkspace(300);
        fs.mkdirSync(path.join(dir, 'sub'));
        for (let i = 0; i < 100; i++) fs.writeFileSync(path.join(dir, 'sub', `g${i}.txt`), 'x');
        expect(count(await buildFileTree(dir, '', { maxEntries: 50 }))).toBeLessThanOrEqual(50);
        expect(count(await buildFileTree(dir))).toBe(401);
    });

    it('shares one build between concurrent callers until the tree changes', async () => {
        const dir = tempWorkspace(5);
        const a = buildFileTreeShared(dir);
        expect(buildFileTreeShared(dir)).toBe(a);
        markFileTreeDirty(dir);
        const b = buildFileTreeShared(dir);
        expect(b).not.toBe(a);
        expect(buildFileTreeShared(dir)).toBe(b);
        expect(count(await b)).toBe(5);
    });
});

// These cases time real watcher delivery (FSEvents on macOS, inotify on
// Linux) against waits of 0.8–2.5 s. A Mac whose fseventsd is struggling
// fails them without any bug in the watcher: on 2026-11-19 the test Mac mac2
// had a full data volume (215 MB free), and recursive fs.watch events there
// arrived only after several seconds, so all four cases failed on origin/main,
// while mac1 passed them. Check `df -h ~` before reading a red here as a regression.
describe('watcher flood', () => {
    it('collapses thousands of new files into a bounded number of events', async () => {
        const dir = tempWorkspace(0);
        const events: FileChangeEvent[] = [];
        workspaceFileWatcher.startWatching('flood-ws', dir, event => events.push(event));
        await wait(300);
        for (let i = 0; i < 3000; i++) fs.writeFileSync(path.join(dir, `n${i}.txt`), 'x');
        await wait(2500);
        expect(events.length).toBeGreaterThan(0);
        expect(events.length).toBeLessThan(600);
        expect(events.at(-1)?.path).toBe('');
    }, 15_000);

    it('keeps refreshing during a flood that never goes quiet', async () => {
        const dir = tempWorkspace(0);
        const events: FileChangeEvent[] = [];
        workspaceFileWatcher.startWatching('long-ws', dir, event => events.push(event));
        await wait(300);
        for (let i = 0; i < 600; i++) fs.writeFileSync(path.join(dir, `a${i}.txt`), 'x');
        // Keep writing every 200 ms for ~11 s — never a 1 s quiet gap.
        for (let round = 0; round < 55; round++) {
            fs.writeFileSync(path.join(dir, `b${round}.txt`), 'x');
            await wait(200);
        }
        const trickleEnded = Date.now();
        const firstCoarse = events.find(e => e.path === '');
        expect(firstCoarse).toBeDefined();
        // The refresh arrived while writes were still going, not only after they stopped.
        expect(Date.parse(firstCoarse!.timestamp)).toBeLessThan(trickleEnded - 3000);
    }, 30_000);

    it('still reports single file changes by path', async () => {
        const dir = tempWorkspace(0);
        const events: FileChangeEvent[] = [];
        workspaceFileWatcher.startWatching('single-ws', dir, event => events.push(event));
        await wait(300);
        fs.writeFileSync(path.join(dir, 'a.txt'), 'x');
        await wait(800);
        expect(events.map(e => e.path)).toContain('a.txt');
    }, 10_000);

    it('reports changes in subdirectories, including ones made after it started, and skips ignored ones', async () => {
        const dir = tempWorkspace(0);
        fs.mkdirSync(path.join(dir, 'old', 'deep'), { recursive: true });
        const events: FileChangeEvent[] = [];
        workspaceFileWatcher.startWatching('nested-ws', dir, event => events.push(event));
        await wait(300);
        fs.writeFileSync(path.join(dir, 'old', 'deep', 'a.txt'), 'x');
        fs.mkdirSync(path.join(dir, 'new'));
        await wait(200);
        fs.writeFileSync(path.join(dir, 'new', 'b.txt'), 'x');
        fs.mkdirSync(path.join(dir, 'node_modules'));
        await wait(200);
        fs.writeFileSync(path.join(dir, 'node_modules', 'c.txt'), 'x');
        await wait(800);
        const paths = events.map(e => e.path);
        expect(paths).toContain('old/deep/a.txt');
        expect(paths).toContain('new/b.txt');
        expect(paths.some(p => p.startsWith('node_modules'))).toBe(false);
    }, 10_000);
});
