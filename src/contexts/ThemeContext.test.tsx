// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

const state: { settings: unknown } = { settings: undefined };
const appliedPalettes: Array<string | null> = [];

vi.mock('@/hooks/useSettings', () => ({ useSettings: () => ({ settings: state.settings, updateSettings: vi.fn() }) }));
vi.mock('@/hooks/useCustomThemes', () => ({ useCustomThemes: () => ({ themes: [] }) }));
vi.mock('@/hooks/usePluginThemes', () => ({ usePluginThemes: () => ({ applyTheme: vi.fn(), themes: [], isLoading: false }) }));
vi.mock('@/lib/settingsSync', () => ({ settingsSyncClient: { addSettingsListener: () => () => {} } }));
vi.mock('@/themes/theme-utils', () => ({
    applyBase46Theme: (name: string | null) => appliedPalettes.push(name),
    applyBase46ThemeForMode: async () => {},
    setCustomThemesCache: () => {},
    applyPluginThemeCSSVariables: () => {},
    clearPluginThemeCSSVariables: () => {},
}));

import { ThemeProvider } from './ThemeContext';

let osDark = false;
let classHistory: string[] = [];
let observer: MutationObserver;

beforeEach(() => {
    Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
    window.matchMedia = ((query: string) => ({
        matches: query.includes('dark') ? osDark : !osDark,
        media: query,
        addEventListener: () => {},
        removeEventListener: () => {},
    })) as unknown as typeof window.matchMedia;
    appliedPalettes.length = 0;
    classHistory = [];
    observer = new MutationObserver(() => classHistory.push(document.documentElement.className));
    observer.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] });
});

afterEach(() => {
    observer.disconnect();
    document.documentElement.className = '';
    state.settings = undefined;
});

const darkSettings = {
    general: { theme: 'dark' },
    ui: { fontSize: 13, density: 'compact' },
    themeConfig: { darkTheme: 'onedark', lightTheme: 'one_light' },
};

async function launch() {
    const root = createRoot(document.createElement('div'));
    await act(() => root.render(<ThemeProvider>{null}</ThemeProvider>));
    state.settings = darkSettings;
    await act(() => root.render(<ThemeProvider>{null}</ThemeProvider>));
    await act(async () => {
        await new Promise(r => setTimeout(r, 20));
    });
    classHistory.push(document.documentElement.className);
    return () => act(() => root.unmount());
}

it('a dark-theme user on a light OS never gets the light class or palette at launch (user report by email)', async () => {
    osDark = false;
    // The index.html bootstrap replayed the cached dark mode.
    document.documentElement.classList.add('dark');
    const unmount = await launch();
    expect(classHistory.filter(c => c.split(' ').includes('light'))).toEqual([]);
    expect(document.documentElement.classList.contains('dark')).toBe(true);
    expect(appliedPalettes).not.toContain('one_light');
    expect(appliedPalettes.at(-1)).toBe('onedark');
    await unmount();
});

it('without a cached appearance the saved dark theme still wins over a light OS once settings load', async () => {
    osDark = false;
    const unmount = await launch();
    expect(document.documentElement.classList.contains('dark')).toBe(true);
    expect(appliedPalettes).not.toContain('one_light');
    await unmount();
});
