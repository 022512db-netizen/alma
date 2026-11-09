// @vitest-environment jsdom
import { act } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, fallback?: string) => fallback || key }) }));
import { browseHostFolders, pickHostFolder } from './hostFolderPicker';

const BASE = 'https://alma-e2e.local';

// The host: /Users/me (home) holds proj; /Users/me/proj holds src.
function hostFetch() {
    return vi.fn(async (url: string) => {
        const path = new URL(url).searchParams.get('path') || '/Users/me';
        const tree: Record<string, string[]> = { '/Users/me': ['proj'], '/Users/me/proj': ['src'], '/Users': ['me'] };
        if (!tree[path]) return { ok: false, status: 404, json: async () => ({ error: `Folder not found: ${path}` }) };
        const parent = path === '/Users' ? '/' : path.slice(0, path.lastIndexOf('/')) || '/';
        return {
            ok: true,
            status: 200,
            json: async () => ({ path, parent, home: '/Users/me', entries: tree[path].map(name => ({ name, path: `${path}/${name}` })) }),
        };
    });
}

const settle = async () => {
    for (let i = 0; i < 5; i++) await act(async () => new Promise(r => setTimeout(r, 0)));
};
const button = (text: string) => {
    const b = Array.from(document.querySelectorAll('button')).find(el => el.textContent?.trim() === text);
    if (!b) throw new Error(`no ${text} button in ${document.body.textContent}`);
    return b;
};

describe('host folder picker', () => {
    afterEach(() => {
        vi.unstubAllGlobals();
        document.body.innerHTML = '';
    });

    it('lists the host folders over the bridge base, and reports the host error', async () => {
        const fetch = hostFetch();
        vi.stubGlobal('fetch', fetch);
        const home = await browseHostFolders('', BASE);
        expect(fetch).toHaveBeenCalledWith(`${BASE}/api/fs/browse`);
        expect(home.entries.map(e => e.path)).toEqual(['/Users/me/proj']);
        await browseHostFolders('/Users/me/proj', BASE);
        expect(fetch).toHaveBeenLastCalledWith(`${BASE}/api/fs/browse?path=%2FUsers%2Fme%2Fproj`);
        await expect(browseHostFolders('/nope', BASE)).rejects.toThrow('Folder not found: /nope');
    });

    it('walks into a host folder and resolves it on Choose', async () => {
        Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
        vi.stubGlobal('fetch', hostFetch());
        let picked: Promise<string | null> = Promise.resolve(null);
        await act(async () => {
            picked = pickHostFolder(BASE);
        });
        await settle();
        expect(document.body.textContent).toContain('Choose a folder');
        expect(document.body.textContent).toContain('/Users/me');
        await act(async () => button('proj').click());
        await settle();
        expect(document.body.textContent).toContain('src');
        await act(async () => button('Choose').click());
        await expect(picked).resolves.toBe('/Users/me/proj');
    });

    it('resolves null on Cancel', async () => {
        Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
        vi.stubGlobal('fetch', hostFetch());
        let picked: Promise<string | null> = Promise.resolve('x');
        await act(async () => {
            picked = pickHostFolder(BASE);
        });
        await settle();
        await act(async () => button('Cancel').click());
        await expect(picked).resolves.toBeNull();
    });
});
