import { describe, expect, it, vi } from 'vitest';

const probe = vi.hoisted(() => ({ stdout: '' }));
vi.mock('./remote/remoteHostService', () => ({
    execOnHost: vi.fn(async () => ({ exitCode: 0, stdout: probe.stdout, stderr: '' })),
    buildSshArgs: vi.fn(() => []),
    getRemoteHost: vi.fn(() => ({ name: 'h', sshTarget: 'h' })),
}));

import { PreviewServerManager } from './previewServerManager';

describe('detectRemoteProjectType', () => {
    const detect = (stdout: string, options?: { entryFile?: string; staticOnly?: boolean }) => {
        probe.stdout = stdout;
        return new PreviewServerManager().detectRemoteProjectType('host', '/w', options);
    };

    it('serves a chosen HTML file with python3 when there is no root index.html', async () => {
        expect((await detect('__ALMA_PY3__\n', { entryFile: 'lean/STATEMENTS.html' })).type).toBe('static');
    });
    it('still needs python3 or a project to start anything', async () => {
        expect((await detect('', { entryFile: 'lean/STATEMENTS.html' })).type).toBe('unknown');
        expect((await detect('__ALMA_PY3__\n')).type).toBe('unknown');
    });
    it('keeps a dev-server project on its dev server unless the file is opened on its own', async () => {
        const vite = '__ALMA_PKG__\n{"devDependencies":{"vite":"5"}}\n__ALMA_PKG_END__\n__ALMA_PY3__\n';
        expect((await detect(vite, { entryFile: 'a.html' })).type).toBe('bun-vite');
        expect((await detect(vite, { entryFile: 'a.html', staticOnly: true })).type).toBe('static');
    });
});
