import { describe, expect, it, vi } from 'vitest';

// Three remote workspaces share /root/projects; the path lookup answers with
// the first one's host, as getWorkspaceByPath(path) does.
vi.mock('./database-sqlite', () => ({
    databaseService: {
        getWorkspaceByPath: () => ({ id: 'wa', path: '/root/projects', remoteHostId: 'host-a' }),
    },
}));

const calls: string[] = [];
vi.mock('./remote/daemonManager', () => ({
    getRemoteDaemon: (hostId: string) => ({
        call: async (method: string, params: { path: string }) => {
            calls.push(`${hostId} ${method} ${params.path}`);
            return [{ name: `${hostId}.txt`, path: `${hostId}.txt`, type: 'file' }];
        },
    }),
}));

import { buildFileTreeShared } from './fileWatcher';
import { resolveHostIdForPath, runWithWorkspaceHost } from './remote/remoteHostService';

describe('workspaces with one path on several hosts (Discord: Notalk)', () => {
    it("builds each workspace's tree on its own host", async () => {
        const trees = await Promise.all(
            ['host-a', 'host-b', 'host-c'].map(host => runWithWorkspaceHost('/root/projects', host, () => buildFileTreeShared('/root/projects')))
        );
        expect(trees.map(t => t[0].name)).toEqual(['host-a.txt', 'host-b.txt', 'host-c.txt']);
        expect(calls.sort()).toEqual(['host-a tree /root/projects', 'host-b tree /root/projects', 'host-c tree /root/projects']);
    });

    it('scopes only the workspace path, and a local workspace stays local', () => {
        expect(runWithWorkspaceHost('/root/projects', null, () => resolveHostIdForPath('/root/projects'))).toBeNull();
        expect(runWithWorkspaceHost('/root/other', 'host-b', () => resolveHostIdForPath('/root/projects'))).toBe('host-a');
        expect(resolveHostIdForPath('/root/projects')).toBe('host-a');
    });
});
