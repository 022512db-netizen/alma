/**
 * Theme Manager for Plugin-Provided Themes
 *
 * Manages themes registered by plugins, providing:
 * - Theme registration and storage
 * - Theme application to the renderer
 * - Synchronization with the settings system
 */

import { BrowserWindow } from '../headless/electron-shim';

// ============================================================================
// Theme Types
// ============================================================================

export interface PluginThemeColors {
    // Base colors
    background: string;
    foreground: string;
    card: string;
    cardForeground: string;
    popover: string;
    popoverForeground: string;
    primary: string;
    primaryForeground: string;
    secondary: string;
    secondaryForeground: string;
    muted: string;
    mutedForeground: string;
    accent: string;
    accentForeground: string;
    destructive: string;
    destructiveForeground: string;
    border: string;
    input: string;
    ring: string;

    // Chart colors (optional)
    chart1?: string;
    chart2?: string;
    chart3?: string;
    chart4?: string;
    chart5?: string;

    // Sidebar colors (optional)
    sidebar?: string;
    sidebarForeground?: string;
    sidebarPrimary?: string;
    sidebarPrimaryForeground?: string;
    sidebarAccent?: string;
    sidebarAccentForeground?: string;
    sidebarBorder?: string;
    sidebarRing?: string;

    // Chat colors (optional)
    chatUserBg?: string;
    chatUserForeground?: string;

    // Syntax highlighting (optional)
    syntaxBg?: string;
    syntaxFg?: string;
    syntaxComment?: string;
    syntaxVariable?: string;
    syntaxConstant?: string;
    syntaxString?: string;
    syntaxRegex?: string;
    syntaxFunction?: string;
    syntaxKeyword?: string;
    syntaxClass?: string;
    syntaxTag?: string;
    syntaxAttribute?: string;
    syntaxSelection?: string;
}

export interface PluginTheme {
    id: string;
    pluginId: string;
    name: string;
    displayName: string;
    type: 'dark' | 'light';
    colors: PluginThemeColors;
    description?: string;
    author?: string;
    previewColors?: string[]; // For UI display
}

export interface PluginThemeInfo {
    id: string;
    pluginId: string;
    name: string;
    displayName: string;
    type: 'dark' | 'light';
    description?: string;
    author?: string;
    previewColors: string[];
}

// ============================================================================
// Theme Manager Class
// ============================================================================

class ThemeManager {
    private themes: Map<string, PluginTheme> = new Map();
    private currentThemeId: string | null = null;
    private listeners: Set<(themes: PluginThemeInfo[]) => void> = new Set();

    /**
     * Register a theme from a plugin
     */
    registerTheme(theme: PluginTheme): void {
        // Generate preview colors if not provided
        if (!theme.previewColors) {
            theme.previewColors = [
                theme.colors.background,
                theme.colors.primary,
                theme.colors.accent,
                theme.colors.secondary,
                theme.colors.muted,
                theme.colors.foreground,
            ];
        }

        this.themes.set(theme.id, theme);
        console.log(`[ThemeManager] Registered theme: ${theme.displayName} (${theme.id}) from plugin ${theme.pluginId}`);

        // Notify listeners
        this.notifyListeners();
    }

    /**
     * Unregister a theme
     */
    unregisterTheme(themeId: string): boolean {
        const result = this.themes.delete(themeId);
        if (result) {
            console.log(`[ThemeManager] Unregistered theme: ${themeId}`);
            this.notifyListeners();
        }
        return result;
    }

    /**
     * Unregister all themes from a plugin
     */
    unregisterPluginThemes(pluginId: string): void {
        const themesToRemove: string[] = [];
        for (const [id, theme] of this.themes) {
            if (theme.pluginId === pluginId) {
                themesToRemove.push(id);
            }
        }
        for (const id of themesToRemove) {
            this.themes.delete(id);
        }
        if (themesToRemove.length > 0) {
            console.log(`[ThemeManager] Unregistered ${themesToRemove.length} themes from plugin ${pluginId}`);
            this.notifyListeners();
        }
    }

    /**
     * Get a theme by ID
     */
    getTheme(themeId: string): PluginTheme | undefined {
        return this.themes.get(themeId);
    }

    /**
     * Get all registered themes
     */
    getAllThemes(): PluginTheme[] {
        return Array.from(this.themes.values());
    }

    /**
     * Get theme info for UI display
     */
    getThemeInfoList(): PluginThemeInfo[] {
        return this.getAllThemes().map(theme => ({
            id: theme.id,
            pluginId: theme.pluginId,
            name: theme.name,
            displayName: theme.displayName,
            type: theme.type,
            description: theme.description,
            author: theme.author,
            previewColors: theme.previewColors || [],
        }));
    }

    /**
     * Get dark themes
     */
    getDarkThemes(): PluginThemeInfo[] {
        return this.getThemeInfoList().filter(t => t.type === 'dark');
    }

    /**
     * Get light themes
     */
    getLightThemes(): PluginThemeInfo[] {
        return this.getThemeInfoList().filter(t => t.type === 'light');
    }

    /**
     * Convert theme colors to CSS variables
     */
    themeToCSSVariables(theme: PluginTheme): Record<string, string> {
        const c = theme.colors;
        const vars: Record<string, string> = {
            '--background': c.background,
            '--foreground': c.foreground,
            '--card': c.card,
            '--card-foreground': c.cardForeground,
            '--popover': c.popover,
            '--popover-foreground': c.popoverForeground,
            '--primary': c.primary,
            '--primary-foreground': c.primaryForeground,
            '--secondary': c.secondary,
            '--secondary-foreground': c.secondaryForeground,
            '--muted': c.muted,
            '--muted-foreground': c.mutedForeground,
            '--accent': c.accent,
            '--accent-foreground': c.accentForeground,
            '--destructive': c.destructive,
            '--destructive-foreground': c.destructiveForeground,
            '--border': c.border,
            '--input': c.input,
            '--ring': c.ring,
        };

        // Optional chart colors
        if (c.chart1) vars['--chart-1'] = c.chart1;
        if (c.chart2) vars['--chart-2'] = c.chart2;
        if (c.chart3) vars['--chart-3'] = c.chart3;
        if (c.chart4) vars['--chart-4'] = c.chart4;
        if (c.chart5) vars['--chart-5'] = c.chart5;

        // Optional sidebar colors
        if (c.sidebar) vars['--sidebar'] = c.sidebar;
        if (c.sidebarForeground) vars['--sidebar-foreground'] = c.sidebarForeground;
        if (c.sidebarPrimary) vars['--sidebar-primary'] = c.sidebarPrimary;
        if (c.sidebarPrimaryForeground) vars['--sidebar-primary-foreground'] = c.sidebarPrimaryForeground;
        if (c.sidebarAccent) vars['--sidebar-accent'] = c.sidebarAccent;
        if (c.sidebarAccentForeground) vars['--sidebar-accent-foreground'] = c.sidebarAccentForeground;
        if (c.sidebarBorder) vars['--sidebar-border'] = c.sidebarBorder;
        if (c.sidebarRing) vars['--sidebar-ring'] = c.sidebarRing;

        // Optional chat colors
        if (c.chatUserBg) vars['--chat-user-bg'] = c.chatUserBg;
        if (c.chatUserForeground) vars['--chat-user-foreground'] = c.chatUserForeground;

        // Optional syntax highlighting
        if (c.syntaxBg) vars['--syntax-bg'] = c.syntaxBg;
        if (c.syntaxFg) vars['--syntax-fg'] = c.syntaxFg;
        if (c.syntaxComment) vars['--syntax-comment'] = c.syntaxComment;
        if (c.syntaxVariable) vars['--syntax-variable'] = c.syntaxVariable;
        if (c.syntaxConstant) vars['--syntax-constant'] = c.syntaxConstant;
        if (c.syntaxString) vars['--syntax-string'] = c.syntaxString;
        if (c.syntaxRegex) vars['--syntax-regex'] = c.syntaxRegex;
        if (c.syntaxFunction) vars['--syntax-function'] = c.syntaxFunction;
        if (c.syntaxKeyword) vars['--syntax-keyword'] = c.syntaxKeyword;
        if (c.syntaxClass) vars['--syntax-class'] = c.syntaxClass;
        if (c.syntaxTag) vars['--syntax-tag'] = c.syntaxTag;
        if (c.syntaxAttribute) vars['--syntax-attribute'] = c.syntaxAttribute;
        if (c.syntaxSelection) vars['--syntax-selection'] = c.syntaxSelection;

        return vars;
    }

    /**
     * Apply a theme to all browser windows
     */
    applyTheme(themeId: string): boolean {
        const theme = this.themes.get(themeId);
        if (!theme) {
            console.warn(`[ThemeManager] Theme not found: ${themeId}`);
            return false;
        }

        const cssVars = this.themeToCSSVariables(theme);
        this.currentThemeId = themeId;

        // Send to all browser windows
        const windows = BrowserWindow.getAllWindows();
        for (const win of windows) {
            if (!win.isDestroyed()) {
                win.webContents.send('plugin-theme-apply', {
                    themeId,
                    themeName: theme.displayName,
                    type: theme.type,
                    cssVariables: cssVars,
                });
            }
        }

        console.log(`[ThemeManager] Applied theme: ${theme.displayName} (${themeId})`);
        return true;
    }

    /**
     * Clear the currently applied plugin theme
     */
    clearTheme(): void {
        this.currentThemeId = null;

        const windows = BrowserWindow.getAllWindows();
        for (const win of windows) {
            if (!win.isDestroyed()) {
                win.webContents.send('plugin-theme-clear');
            }
        }

        console.log(`[ThemeManager] Cleared plugin theme`);
    }

    /**
     * Get the currently applied theme ID
     */
    getCurrentThemeId(): string | null {
        // Only a theme that is still registered: uninstalling (or disabling)
        // the plugin that provides the applied theme leaves no theme to
        // report. The id is kept, so a plugin reload that registers the
        // theme again reports it again.
        return this.currentThemeId && this.themes.has(this.currentThemeId) ? this.currentThemeId : null;
    }

    /**
     * Add a listener for theme changes
     */
    addListener(listener: (themes: PluginThemeInfo[]) => void): () => void {
        this.listeners.add(listener);
        return () => this.listeners.delete(listener);
    }

    /**
     * Notify all listeners of theme changes
     */
    private notifyListeners(): void {
        const themes = this.getThemeInfoList();
        for (const listener of this.listeners) {
            try {
                listener(themes);
            } catch (error) {
                console.error('[ThemeManager] Listener error:', error);
            }
        }
    }
}

// Singleton instance
export const themeManager = new ThemeManager();
