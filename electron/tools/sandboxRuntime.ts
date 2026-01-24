/**
 * Sandbox Runtime integration for Alma
 *
 * This module provides OS-level sandboxing for bash command execution using
 * @anthropic-ai/sandbox-runtime. It restricts filesystem and network access
 * to prevent unintended side effects from AI-executed commands.
 */

import { SandboxManager, type SandboxRuntimeConfig } from '@anthropic-ai/sandbox-runtime';
import { getWorkspaceRoot } from './utils';
import os from 'node:os';

let initialized = false;
let initializationPromise: Promise<void> | null = null;

/**
 * Check if the current platform supports sandboxing
 */
export function isSandboxSupported(): boolean {
    return SandboxManager.isSupportedPlatform();
}

/**
 * Get the default sandbox configuration for Alma
 *
 * This configuration:
 * - Allows writing to the workspace directory, /tmp, and common temp locations
 * - Denies reading sensitive files like ~/.ssh, ~/.aws
 * - Allows network access to common development domains
 */
export function getDefaultSandboxConfig(): SandboxRuntimeConfig {
    const workspaceRoot = getWorkspaceRoot();
    const homeDir = os.homedir();

    return {
        network: {
            // Allow common development domains
            allowedDomains: [
                // Package registries
                'registry.npmjs.org',
                '*.npmjs.org',
                'registry.yarnpkg.com',
                'pypi.org',
                '*.pypi.org',
                'rubygems.org',
                'crates.io',
                '*.crates.io',
                // Git hosting
                'github.com',
                '*.github.com',
                'gitlab.com',
                '*.gitlab.com',
                'bitbucket.org',
                '*.bitbucket.org',
                // CDNs
                '*.githubusercontent.com',
                '*.cloudflare.com',
                '*.fastly.net',
                // Common APIs
                'api.anthropic.com',
                'api.openai.com',
                // Allow localhost for dev servers
                'localhost',
            ],
            deniedDomains: [],
            allowAllUnixSockets: true, // Allow Docker, etc.
        },
        filesystem: {
            // Deny reading sensitive directories
            denyRead: [
                `${homeDir}/.ssh`,
                `${homeDir}/.aws`,
                `${homeDir}/.gnupg`,
                `${homeDir}/.config/gcloud`,
                `${homeDir}/.kube`,
                `${homeDir}/.docker/config.json`,
            ],
            // Allow writing to workspace and temp directories
            allowWrite: [
                workspaceRoot,
                '/tmp',
                `${homeDir}/.npm`,
                `${homeDir}/.cache`,
                `${homeDir}/.local/share`,
                '/var/folders', // macOS temp
            ],
            // Deny writing to sensitive locations within allowed paths
            denyWrite: ['.env', '.env.local', '.env.production', '*.pem', '*.key'],
            allowGitConfig: true, // Allow git operations
        },
        // Ignore some common false positives
        ignoreViolations: {
            '*': ['/dev/null', '/dev/urandom', '/dev/random'],
        },
    };
}

/**
 * Initialize the sandbox runtime
 * This should be called once at application startup
 */
export async function initializeSandbox(customConfig?: Partial<SandboxRuntimeConfig>): Promise<void> {
    if (initialized) {
        return;
    }

    if (initializationPromise) {
        return initializationPromise;
    }

    initializationPromise = (async () => {
        if (!isSandboxSupported()) {
            console.warn('[Sandbox] Platform not supported, sandboxing disabled');
            return;
        }

        // Check dependencies
        const deps = SandboxManager.checkDependencies();
        if (deps.errors.length > 0) {
            console.warn('[Sandbox] Dependencies not available:', deps.errors);
            return;
        }
        if (deps.warnings.length > 0) {
            console.warn('[Sandbox] Dependency warnings:', deps.warnings);
        }

        const config = {
            ...getDefaultSandboxConfig(),
            ...customConfig,
            network: {
                ...getDefaultSandboxConfig().network,
                ...customConfig?.network,
            },
            filesystem: {
                ...getDefaultSandboxConfig().filesystem,
                ...customConfig?.filesystem,
            },
        };

        try {
            await SandboxManager.initialize(config, undefined, false);
            initialized = true;
            console.log('[Sandbox] Initialized successfully');
        } catch (error) {
            console.error('[Sandbox] Failed to initialize:', error);
            throw error;
        }
    })();

    return initializationPromise;
}

/**
 * Check if sandbox is initialized and ready
 */
export function isSandboxInitialized(): boolean {
    return initialized && SandboxManager.isSandboxingEnabled();
}

/**
 * Wrap a command with sandbox restrictions
 *
 * @param command - The command to wrap
 * @param shell - Optional shell binary path
 * @returns The wrapped command string that can be executed
 */
export async function wrapCommandWithSandbox(command: string, shell?: string): Promise<string> {
    if (!initialized) {
        await initializeSandbox();
    }

    if (!isSandboxInitialized()) {
        // Sandbox not available, return original command
        return command;
    }

    try {
        const wrappedCommand = await SandboxManager.wrapWithSandbox(command, shell);
        return wrappedCommand;
    } catch (error) {
        console.error('[Sandbox] Failed to wrap command:', error);
        // Fall back to original command if wrapping fails
        return command;
    }
}

/**
 * Annotate stderr with sandbox violation information
 *
 * @param command - The original command that was executed
 * @param stderr - The stderr output from the command
 * @returns Annotated stderr with violation information
 */
export function annotateSandboxViolations(command: string, stderr: string): string {
    if (!isSandboxInitialized()) {
        return stderr;
    }

    return SandboxManager.annotateStderrWithSandboxFailures(command, stderr);
}

/**
 * Update sandbox configuration at runtime
 *
 * @param newConfig - The new configuration to apply
 */
export function updateSandboxConfig(newConfig: SandboxRuntimeConfig): void {
    if (!isSandboxInitialized()) {
        console.warn('[Sandbox] Cannot update config: sandbox not initialized');
        return;
    }

    SandboxManager.updateConfig(newConfig);
}

/**
 * Reset and cleanup sandbox resources
 * Call this when shutting down the application
 */
export async function resetSandbox(): Promise<void> {
    if (!initialized) {
        return;
    }

    try {
        await SandboxManager.reset();
        initialized = false;
        initializationPromise = null;
        console.log('[Sandbox] Reset successfully');
    } catch (error) {
        console.error('[Sandbox] Failed to reset:', error);
    }
}

/**
 * Get warnings about glob patterns that don't work on Linux
 */
export function getLinuxGlobWarnings(): string[] {
    if (!isSandboxInitialized()) {
        return [];
    }

    return SandboxManager.getLinuxGlobPatternWarnings();
}
