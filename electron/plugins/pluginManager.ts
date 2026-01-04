import * as fs from 'fs';
import * as path from 'path';
import { app } from 'electron';
import { createHash } from 'crypto';
import {
    type PluginManifest,
    type PluginInfo,
    type PluginSource,
    type PluginPermission,
    type PluginPermissionRecord,
    type PluginActivation,
    type Disposable,
    PluginManifestSchema,
} from './types';
import { pluginHooks } from './hooks';
import { createPluginContext, type PluginContext } from './context';

// ============================================================================
// Plugin Manager Types
// ============================================================================

interface PluginDBState {
    id: string;
    name: string;
    version: string;
    description: string;
    author: string;
    icon?: string;
    source: PluginSource;
    sourcePath: string;
    manifest: string;
    enabled: boolean;
    settings: string;
    installedAt: string;
    updatedAt: string;
}

interface PluginPermissionDBState {
    pluginId: string;
    permission: string;
    status: 'granted' | 'denied' | 'pending';
    grantedAt?: string;
}

type GetPluginStatesCallback = () => Promise<PluginDBState[]>;
type SavePluginStateCallback = (state: PluginDBState) => Promise<void>;
type DeletePluginStateCallback = (id: string) => Promise<boolean>;
type GetPluginPermissionsCallback = (pluginId: string) => Promise<PluginPermissionDBState[]>;
type SavePluginPermissionCallback = (state: PluginPermissionDBState) => Promise<void>;

// ============================================================================
// Plugin Module Types
// ============================================================================

interface PluginModule {
    activate?: (ctx: PluginContext) => Promise<PluginActivation> | PluginActivation;
    deactivate?: () => Promise<void> | void;
    default?: (ctx: PluginContext) => Promise<PluginActivation> | PluginActivation;
}

// ============================================================================
// Plugin Manager Class
// ============================================================================

class PluginManager {
    private plugins: Map<string, PluginInfo> = new Map();
    private activePlugins: Map<string, PluginActivation> = new Map();
    private pluginContexts: Map<string, PluginContext> = new Map();
    private pluginDisposables: Map<string, Disposable[]> = new Map();

    private localPluginsPath: string;
    private globalPluginsPath: string;
    private npmCachePath: string;
    private initialized = false;

    // Database callbacks
    private getPluginStates: GetPluginStatesCallback | null = null;
    private savePluginState: SavePluginStateCallback | null = null;
    private deletePluginState: DeletePluginStateCallback | null = null;
    private getPluginPermissions: GetPluginPermissionsCallback | null = null;
    private savePluginPermission: SavePluginPermissionCallback | null = null;

    constructor() {
        // Local plugins: .alma/plugins/ in workspace
        this.localPluginsPath = '.alma/plugins';
        // Global plugins: ~/.config/alma/plugins/
        this.globalPluginsPath = path.join(app.getPath('home'), '.config', 'alma', 'plugins');
        // NPM cache: ~/.cache/alma/plugins/
        this.npmCachePath = path.join(app.getPath('home'), '.cache', 'alma', 'plugins');
    }

    /**
     * Set database callbacks
     */
    setDBCallbacks(
        getStates: GetPluginStatesCallback,
        saveState: SavePluginStateCallback,
        deleteState: DeletePluginStateCallback,
        getPermissions: GetPluginPermissionsCallback,
        savePermission: SavePluginPermissionCallback
    ): void {
        this.getPluginStates = getStates;
        this.savePluginState = saveState;
        this.deletePluginState = deleteState;
        this.getPluginPermissions = getPermissions;
        this.savePluginPermission = savePermission;
    }

    /**
     * Get global plugins directory path
     */
    getGlobalPluginsPath(): string {
        return this.globalPluginsPath;
    }

    /**
     * Get local plugins directory path for a workspace
     */
    getLocalPluginsPath(workspacePath: string): string {
        return path.join(workspacePath, this.localPluginsPath);
    }

    /**
     * Generate unique plugin ID from path
     */
    private generatePluginId(pluginPath: string): string {
        return createHash('sha256').update(pluginPath).digest('hex').substring(0, 16);
    }

    /**
     * Parse and validate plugin manifest
     */
    private parseManifest(manifestPath: string): PluginManifest | null {
        try {
            const content = fs.readFileSync(manifestPath, 'utf-8');
            const json = JSON.parse(content);
            const result = PluginManifestSchema.safeParse(json);

            if (!result.success) {
                console.error(`[Plugins] Invalid manifest at ${manifestPath}:`, result.error.issues);
                return null;
            }

            return result.data as PluginManifest;
        } catch (error) {
            console.error(`[Plugins] Failed to parse manifest at ${manifestPath}:`, error);
            return null;
        }
    }

    /**
     * Scan a directory for plugins
     */
    private async scanPluginsDirectory(dirPath: string, source: PluginSource): Promise<Array<{ path: string; manifest: PluginManifest }>> {
        void source;
        const plugins: Array<{ path: string; manifest: PluginManifest }> = [];

        if (!fs.existsSync(dirPath)) {
            return plugins;
        }

        try {
            const entries = fs.readdirSync(dirPath, { withFileTypes: true });

            for (const entry of entries) {
                if (!entry.isDirectory()) continue;

                const pluginDir = path.join(dirPath, entry.name);
                const manifestPath = path.join(pluginDir, 'manifest.json');

                if (!fs.existsSync(manifestPath)) {
                    // Try package.json for npm-style plugins
                    const packagePath = path.join(pluginDir, 'package.json');
                    if (fs.existsSync(packagePath)) {
                        // TODO: Parse package.json and convert to manifest format
                        continue;
                    }
                    continue;
                }

                const manifest = this.parseManifest(manifestPath);
                if (manifest) {
                    plugins.push({ path: pluginDir, manifest });
                }
            }
        } catch (error) {
            console.error(`[Plugins] Error scanning directory ${dirPath}:`, error);
        }

        return plugins;
    }

    /**
     * Load all plugins
     */
    async loadPlugins(workspacePath?: string): Promise<PluginInfo[]> {
        console.log('[Plugins] Loading plugins...');

        // Ensure directories exist
        fs.mkdirSync(this.globalPluginsPath, { recursive: true });
        fs.mkdirSync(this.npmCachePath, { recursive: true });

        // Scan global plugins
        const globalPlugins = await this.scanPluginsDirectory(this.globalPluginsPath, 'global');
        console.log(`[Plugins] Found ${globalPlugins.length} global plugins`);

        // Scan local plugins if workspace provided
        let localPlugins: Array<{ path: string; manifest: PluginManifest }> = [];
        if (workspacePath) {
            const localPath = this.getLocalPluginsPath(workspacePath);
            localPlugins = await this.scanPluginsDirectory(localPath, 'local');
            console.log(`[Plugins] Found ${localPlugins.length} local plugins`);
        }

        // Get DB states
        let dbStates: Map<string, PluginDBState> = new Map();
        if (this.getPluginStates) {
            try {
                const states = await this.getPluginStates();
                dbStates = new Map(states.map(s => [s.id, s]));
            } catch (error) {
                console.error('[Plugins] Failed to get DB states:', error);
            }
        }

        // Combine and process plugins
        const allPlugins = [
            ...globalPlugins.map(p => ({ ...p, source: 'global' as PluginSource })),
            ...localPlugins.map(p => ({ ...p, source: 'local' as PluginSource })),
        ];

        const now = new Date().toISOString();

        for (const { path: pluginPath, manifest, source } of allPlugins) {
            const id = manifest.id || this.generatePluginId(pluginPath);
            const dbState = dbStates.get(id);

            // Get permissions
            let permissions: PluginPermissionRecord[] = [];
            if (this.getPluginPermissions) {
                try {
                    const perms = await this.getPluginPermissions(id);
                    permissions = perms.map(p => ({
                        pluginId: p.pluginId,
                        permission: p.permission as PluginPermission,
                        status: p.status,
                        grantedAt: p.grantedAt,
                    }));
                } catch (error) {
                    console.error(`[Plugins] Failed to get permissions for ${id}:`, error);
                }
            }

            const pluginInfo: PluginInfo = {
                id,
                name: manifest.name,
                version: manifest.version,
                description: manifest.description,
                author: manifest.author,
                icon: manifest.icon,
                type: manifest.type,
                source,
                sourcePath: pluginPath,
                manifest,
                status: dbState?.enabled ? 'enabled' : 'disabled',
                enabled: dbState?.enabled ?? true,
                permissions,
                settings: dbState?.settings ? JSON.parse(dbState.settings) : {},
                installedAt: dbState?.installedAt ?? now,
                updatedAt: dbState?.updatedAt ?? now,
            };

            this.plugins.set(id, pluginInfo);

            // Save to DB if new
            if (!dbState && this.savePluginState) {
                await this.savePluginState({
                    id,
                    name: manifest.name,
                    version: manifest.version,
                    description: manifest.description,
                    author: typeof manifest.author === 'string' ? manifest.author : manifest.author.name,
                    icon: manifest.icon,
                    source,
                    sourcePath: pluginPath,
                    manifest: JSON.stringify(manifest),
                    enabled: true,
                    settings: '{}',
                    installedAt: now,
                    updatedAt: now,
                });
            }
        }

        this.initialized = true;
        console.log(`[Plugins] Loaded ${this.plugins.size} plugins`);

        return Array.from(this.plugins.values());
    }

    /**
     * Activate a plugin
     */
    async activatePlugin(id: string): Promise<boolean> {
        const plugin = this.plugins.get(id);
        if (!plugin) {
            console.error(`[Plugins] Plugin not found: ${id}`);
            return false;
        }

        if (this.activePlugins.has(id)) {
            console.log(`[Plugins] Plugin already active: ${id}`);
            return true;
        }

        try {
            console.log(`[Plugins] Activating plugin: ${plugin.name} (${id})`);

            // Create plugin context
            const context = createPluginContext({
                plugin,
                checkPermission: (permission: PluginPermission) => this.checkPermission(id, permission),
                requestPermission: (permission: PluginPermission) => this.requestPermission(id, permission),
                getSettings: () => plugin.settings,
                saveSettings: async (settings: Record<string, unknown>) => {
                    plugin.settings = settings;
                    if (this.savePluginState) {
                        await this.savePluginState({
                            id: plugin.id,
                            name: plugin.name,
                            version: plugin.version,
                            description: plugin.description,
                            author: typeof plugin.author === 'string' ? plugin.author : plugin.author.name,
                            icon: plugin.icon,
                            source: plugin.source,
                            sourcePath: plugin.sourcePath,
                            manifest: JSON.stringify(plugin.manifest),
                            enabled: plugin.enabled,
                            settings: JSON.stringify(settings),
                            installedAt: plugin.installedAt,
                            updatedAt: new Date().toISOString(),
                        });
                    }
                },
            });

            this.pluginContexts.set(id, context);

            // Load and execute plugin module
            const mainPath = path.join(plugin.sourcePath, plugin.manifest.main);

            if (!fs.existsSync(mainPath)) {
                throw new Error(`Plugin entry point not found: ${mainPath}`);
            }

            // Import the plugin module
            const moduleUrl = `file://${mainPath}`;
            const pluginModule: PluginModule = await import(moduleUrl);

            // Call activate function
            const activate = pluginModule.activate || pluginModule.default;
            if (typeof activate !== 'function') {
                throw new Error('Plugin does not export an activate function');
            }

            const activation = await activate(context);
            this.activePlugins.set(id, activation);

            // Update plugin status
            plugin.status = 'enabled';
            plugin.enabled = true;

            console.log(`[Plugins] Plugin activated: ${plugin.name}`);
            return true;
        } catch (error) {
            console.error(`[Plugins] Failed to activate plugin ${id}:`, error);
            plugin.status = 'error';
            plugin.error = error instanceof Error ? error.message : String(error);
            return false;
        }
    }

    /**
     * Deactivate a plugin
     */
    async deactivatePlugin(id: string): Promise<boolean> {
        const plugin = this.plugins.get(id);
        if (!plugin) {
            console.error(`[Plugins] Plugin not found: ${id}`);
            return false;
        }

        const activation = this.activePlugins.get(id);
        if (!activation) {
            console.log(`[Plugins] Plugin not active: ${id}`);
            return true;
        }

        try {
            console.log(`[Plugins] Deactivating plugin: ${plugin.name} (${id})`);

            // Call dispose
            if (activation.dispose) {
                activation.dispose();
            }

            // Clean up hooks
            pluginHooks.unregisterPlugin(id);

            // Clean up disposables
            const disposables = this.pluginDisposables.get(id) || [];
            for (const disposable of disposables) {
                disposable.dispose();
            }
            this.pluginDisposables.delete(id);

            // Remove from active plugins
            this.activePlugins.delete(id);
            this.pluginContexts.delete(id);

            // Update plugin status
            plugin.status = 'disabled';
            plugin.enabled = false;

            console.log(`[Plugins] Plugin deactivated: ${plugin.name}`);
            return true;
        } catch (error) {
            console.error(`[Plugins] Failed to deactivate plugin ${id}:`, error);
            return false;
        }
    }

    /**
     * Enable a plugin
     */
    async enablePlugin(id: string): Promise<boolean> {
        const plugin = this.plugins.get(id);
        if (!plugin) return false;

        plugin.enabled = true;
        plugin.updatedAt = new Date().toISOString();

        if (this.savePluginState) {
            await this.savePluginState({
                id: plugin.id,
                name: plugin.name,
                version: plugin.version,
                description: plugin.description,
                author: typeof plugin.author === 'string' ? plugin.author : plugin.author.name,
                icon: plugin.icon,
                source: plugin.source,
                sourcePath: plugin.sourcePath,
                manifest: JSON.stringify(plugin.manifest),
                enabled: true,
                settings: JSON.stringify(plugin.settings),
                installedAt: plugin.installedAt,
                updatedAt: plugin.updatedAt,
            });
        }

        return this.activatePlugin(id);
    }

    /**
     * Disable a plugin
     */
    async disablePlugin(id: string): Promise<boolean> {
        const plugin = this.plugins.get(id);
        if (!plugin) return false;

        await this.deactivatePlugin(id);

        plugin.enabled = false;
        plugin.updatedAt = new Date().toISOString();

        if (this.savePluginState) {
            await this.savePluginState({
                id: plugin.id,
                name: plugin.name,
                version: plugin.version,
                description: plugin.description,
                author: typeof plugin.author === 'string' ? plugin.author : plugin.author.name,
                icon: plugin.icon,
                source: plugin.source,
                sourcePath: plugin.sourcePath,
                manifest: JSON.stringify(plugin.manifest),
                enabled: false,
                settings: JSON.stringify(plugin.settings),
                installedAt: plugin.installedAt,
                updatedAt: plugin.updatedAt,
            });
        }

        return true;
    }

    /**
     * Install a plugin from path
     */
    async installPlugin(sourcePath: string, source: PluginSource = 'global'): Promise<PluginInfo | null> {
        const manifestPath = path.join(sourcePath, 'manifest.json');

        if (!fs.existsSync(manifestPath)) {
            console.error(`[Plugins] No manifest.json found at ${sourcePath}`);
            return null;
        }

        const manifest = this.parseManifest(manifestPath);
        if (!manifest) {
            return null;
        }

        const id = manifest.id || this.generatePluginId(sourcePath);

        // Check if already installed
        if (this.plugins.has(id)) {
            console.log(`[Plugins] Plugin already installed: ${id}`);
            return this.plugins.get(id)!;
        }

        // Copy to appropriate directory
        let targetDir: string;
        if (source === 'global') {
            targetDir = path.join(this.globalPluginsPath, manifest.id.replace(/[/@]/g, '-'));
        } else {
            throw new Error('Local plugin installation requires workspace path');
        }

        if (sourcePath !== targetDir) {
            fs.cpSync(sourcePath, targetDir, { recursive: true });
        }

        // Load the plugin
        await this.loadPlugins();

        return this.plugins.get(id) || null;
    }

    /**
     * Uninstall a plugin
     */
    async uninstallPlugin(id: string): Promise<boolean> {
        const plugin = this.plugins.get(id);
        if (!plugin) {
            console.error(`[Plugins] Plugin not found: ${id}`);
            return false;
        }

        // Deactivate first
        await this.deactivatePlugin(id);

        // Remove from filesystem (only for global plugins)
        if (plugin.source === 'global') {
            try {
                fs.rmSync(plugin.sourcePath, { recursive: true, force: true });
            } catch (error) {
                console.error(`[Plugins] Failed to remove plugin files:`, error);
            }
        }

        // Remove from DB
        if (this.deletePluginState) {
            await this.deletePluginState(id);
        }

        // Remove from cache
        this.plugins.delete(id);

        console.log(`[Plugins] Plugin uninstalled: ${plugin.name}`);
        return true;
    }

    /**
     * Check if plugin has permission
     */
    checkPermission(pluginId: string, permission: PluginPermission): boolean {
        const plugin = this.plugins.get(pluginId);
        if (!plugin) return false;

        const permissionRecord = plugin.permissions.find(p => p.permission === permission);
        return permissionRecord?.status === 'granted';
    }

    /**
     * Request permission for a plugin
     */
    async requestPermission(pluginId: string, permission: PluginPermission): Promise<boolean> {
        const plugin = this.plugins.get(pluginId);
        if (!plugin) return false;

        // Check if already granted
        const existing = plugin.permissions.find(p => p.permission === permission);
        if (existing?.status === 'granted') {
            return true;
        }

        // TODO: Show permission request dialog to user
        // For now, auto-grant if in manifest
        const manifestPermissions = plugin.manifest.permissions || [];
        if (manifestPermissions.includes(permission)) {
            const now = new Date().toISOString();
            const record: PluginPermissionRecord = {
                pluginId,
                permission,
                status: 'granted',
                grantedAt: now,
            };

            // Update in-memory
            if (existing) {
                existing.status = 'granted';
                existing.grantedAt = now;
            } else {
                plugin.permissions.push(record);
            }

            // Save to DB
            if (this.savePluginPermission) {
                await this.savePluginPermission({
                    pluginId,
                    permission,
                    status: 'granted',
                    grantedAt: now,
                });
            }

            return true;
        }

        return false;
    }

    /**
     * Grant permission to a plugin
     */
    async grantPermission(pluginId: string, permission: PluginPermission): Promise<boolean> {
        const plugin = this.plugins.get(pluginId);
        if (!plugin) return false;

        const now = new Date().toISOString();
        const existing = plugin.permissions.find(p => p.permission === permission);

        if (existing) {
            existing.status = 'granted';
            existing.grantedAt = now;
        } else {
            plugin.permissions.push({
                pluginId,
                permission,
                status: 'granted',
                grantedAt: now,
            });
        }

        if (this.savePluginPermission) {
            await this.savePluginPermission({
                pluginId,
                permission,
                status: 'granted',
                grantedAt: now,
            });
        }

        return true;
    }

    /**
     * Deny permission to a plugin
     */
    async denyPermission(pluginId: string, permission: PluginPermission): Promise<boolean> {
        const plugin = this.plugins.get(pluginId);
        if (!plugin) return false;

        const existing = plugin.permissions.find(p => p.permission === permission);

        if (existing) {
            existing.status = 'denied';
            existing.grantedAt = undefined;
        } else {
            plugin.permissions.push({
                pluginId,
                permission,
                status: 'denied',
            });
        }

        if (this.savePluginPermission) {
            await this.savePluginPermission({
                pluginId,
                permission,
                status: 'denied',
            });
        }

        return true;
    }

    /**
     * Get all plugins
     */
    getAllPlugins(): PluginInfo[] {
        return Array.from(this.plugins.values());
    }

    /**
     * Get enabled plugins
     */
    getEnabledPlugins(): PluginInfo[] {
        return this.getAllPlugins().filter(p => p.enabled);
    }

    /**
     * Get a plugin by ID
     */
    getPluginById(id: string): PluginInfo | undefined {
        return this.plugins.get(id);
    }

    /**
     * Update plugin settings
     */
    async updatePluginSettings(id: string, settings: Record<string, unknown>): Promise<boolean> {
        const plugin = this.plugins.get(id);
        if (!plugin) return false;

        plugin.settings = { ...plugin.settings, ...settings };
        plugin.updatedAt = new Date().toISOString();

        if (this.savePluginState) {
            await this.savePluginState({
                id: plugin.id,
                name: plugin.name,
                version: plugin.version,
                description: plugin.description,
                author: typeof plugin.author === 'string' ? plugin.author : plugin.author.name,
                icon: plugin.icon,
                source: plugin.source,
                sourcePath: plugin.sourcePath,
                manifest: JSON.stringify(plugin.manifest),
                enabled: plugin.enabled,
                settings: JSON.stringify(plugin.settings),
                installedAt: plugin.installedAt,
                updatedAt: plugin.updatedAt,
            });
        }

        return true;
    }

    /**
     * Get plugin settings
     */
    getPluginSettings(id: string): Record<string, unknown> | undefined {
        return this.plugins.get(id)?.settings;
    }

    /**
     * Activate all enabled plugins
     */
    async activateEnabledPlugins(): Promise<void> {
        const enabledPlugins = this.getEnabledPlugins();
        console.log(`[Plugins] Activating ${enabledPlugins.length} enabled plugins`);

        for (const plugin of enabledPlugins) {
            await this.activatePlugin(plugin.id);
        }
    }

    /**
     * Deactivate all plugins
     */
    async deactivateAllPlugins(): Promise<void> {
        const activeIds = Array.from(this.activePlugins.keys());
        console.log(`[Plugins] Deactivating ${activeIds.length} plugins`);

        for (const id of activeIds) {
            await this.deactivatePlugin(id);
        }
    }

    /**
     * Refresh plugins from filesystem
     */
    async refresh(workspacePath?: string): Promise<PluginInfo[]> {
        await this.deactivateAllPlugins();
        this.plugins.clear();
        this.initialized = false;
        return this.loadPlugins(workspacePath);
    }

    /**
     * Check if initialized
     */
    isInitialized(): boolean {
        return this.initialized;
    }

    /**
     * Get plugin context (for internal use)
     */
    getPluginContext(id: string): PluginContext | undefined {
        return this.pluginContexts.get(id);
    }
}

// Singleton instance
export const pluginManager = new PluginManager();
