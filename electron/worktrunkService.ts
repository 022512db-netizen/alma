import { spawn } from 'child_process';
import * as fs from 'fs';
import * as path from 'path';
import { worktrunkRuntime, type WorktrunkRuntimeStatus } from './worktrunkRuntime';

// ============================================================================
// Worktrunk Detection & Integration
// ============================================================================

export interface WorktrunkStatus {
    isInstalled: boolean;
    installing?: boolean;
    version?: string;
    path?: string;
    error?: string;
}

// Check if worktrunk is installed and get its version
export async function detectWorktrunk(): Promise<WorktrunkStatus> {
    const status = await worktrunkRuntime.detectInstallation();
    return {
        isInstalled: status.installed,
        installing: status.installing,
        version: status.version,
        path: status.path,
        error: status.error,
    };
}

// Install worktrunk if not already installed
export async function installWorktrunk(options?: { version?: string; forceReinstall?: boolean }): Promise<WorktrunkStatus> {
    await worktrunkRuntime.installWorktrunk(options);
    const status = worktrunkRuntime.getStatus();
    return {
        isInstalled: status.installed,
        installing: status.installing,
        version: status.version,
        path: status.path,
        error: status.error,
    };
}

// Get the worktrunk binary path
export function getWorktrunkPath(): string | null {
    return worktrunkRuntime.getWorktrunkPath();
}

// Subscribe to worktrunk status changes
export function onWorktrunkStatusChange(callback: (status: WorktrunkStatus) => void): () => void {
    return worktrunkRuntime.onStatusChange((runtimeStatus: WorktrunkRuntimeStatus) => {
        callback({
            isInstalled: runtimeStatus.installed,
            installing: runtimeStatus.installing,
            version: runtimeStatus.version,
            path: runtimeStatus.path,
            error: runtimeStatus.error,
        });
    });
}

// Create a worktree using worktrunk CLI
// Uses `wt switch -c <branch>` to create a new worktree with the branch
// Worktrunk automatically handles copying node_modules, .env, config files, etc.
export async function wtCreateWorktree(cwd: string, branch: string): Promise<{ path: string; branch: string }> {
    const wtPath = getWorktrunkPath();
    if (!wtPath) {
        throw new Error('Worktrunk is not installed. Please install it first.');
    }

    return new Promise((resolve, reject) => {
        // Use `wt switch -c <branch>` to create and switch to a new worktree
        // The -c flag creates a new branch
        const args = ['switch', '-c', branch];

        const child = spawn(wtPath, args, {
            cwd,
            env: {
                ...global.process.env,
                // Prevent interactive prompts
                CI: 'true',
            },
        });

        let stdout = '';
        let stderr = '';

        child.stdout.on('data', data => {
            stdout += data.toString();
        });

        child.stderr.on('data', data => {
            stderr += data.toString();
        });

        child.on('close', code => {
            if (code === 0) {
                // Worktrunk creates worktrees in a sibling directory
                // The path is typically: <parent-dir>/<branch-name>
                // Try to parse the output first
                const pathMatch = stdout.match(/(?:Switched to|Created|worktree at)\s+['"]?([^\s'"]+)['"]?/i);
                let worktreePath: string;

                if (pathMatch) {
                    worktreePath = pathMatch[1].trim();
                } else {
                    // Fallback: construct the path based on worktrunk's default behavior
                    // Worktrunk typically uses <parent-dir>/<branch-name>
                    const parentDir = path.dirname(cwd);
                    const sanitizedBranch = branch.replace(/\//g, '-');
                    worktreePath = path.join(parentDir, sanitizedBranch);
                }

                resolve({ path: worktreePath, branch });
            } else {
                reject(new Error(stderr || stdout || `wt command failed with code ${code}`));
            }
        });

        child.on('error', err => {
            reject(err);
        });
    });
}

// Remove a worktree using worktrunk CLI
export async function wtRemoveWorktree(cwd: string, branchOrPath: string): Promise<void> {
    const wtPath = getWorktrunkPath();
    if (!wtPath) {
        throw new Error('Worktrunk is not installed. Please install it first.');
    }

    return new Promise((resolve, reject) => {
        const process = spawn(wtPath, ['worktree', 'remove', branchOrPath], { cwd });

        let stderr = '';

        process.stderr.on('data', data => {
            stderr += data.toString();
        });

        process.on('close', code => {
            if (code === 0) {
                resolve();
            } else {
                reject(new Error(stderr || `wt remove command failed with code ${code}`));
            }
        });

        process.on('error', err => {
            reject(err);
        });
    });
}

// ============================================================================
// Project Type Detection & Dependency Setup
// ============================================================================

export type ProjectType = 'npm' | 'yarn' | 'pnpm' | 'bun' | 'pip' | 'poetry' | 'cargo' | 'go' | null;

export interface ProjectTypeInfo {
    type: ProjectType;
    lockFile?: string;
    configFile: string;
}

// Detect the project type based on files in the directory
export async function detectProjectType(projectPath: string): Promise<ProjectTypeInfo | null> {
    try {
        const files = fs.readdirSync(projectPath);

        // Check for Node.js projects (in order of preference based on lock files)
        if (files.includes('bun.lockb') || files.includes('bun.lock')) {
            return { type: 'bun', lockFile: files.includes('bun.lockb') ? 'bun.lockb' : 'bun.lock', configFile: 'package.json' };
        }
        if (files.includes('pnpm-lock.yaml')) {
            return { type: 'pnpm', lockFile: 'pnpm-lock.yaml', configFile: 'package.json' };
        }
        if (files.includes('yarn.lock')) {
            return { type: 'yarn', lockFile: 'yarn.lock', configFile: 'package.json' };
        }
        if (files.includes('package-lock.json')) {
            return { type: 'npm', lockFile: 'package-lock.json', configFile: 'package.json' };
        }
        if (files.includes('package.json')) {
            // No lock file, default to npm
            return { type: 'npm', configFile: 'package.json' };
        }

        // Check for Python projects
        if (files.includes('poetry.lock') || files.includes('pyproject.toml')) {
            const hasPyproject = files.includes('pyproject.toml');
            if (hasPyproject) {
                // Check if it's a poetry project
                const pyprojectPath = path.join(projectPath, 'pyproject.toml');
                const content = fs.readFileSync(pyprojectPath, 'utf-8');
                if (content.includes('[tool.poetry]')) {
                    return { type: 'poetry', lockFile: files.includes('poetry.lock') ? 'poetry.lock' : undefined, configFile: 'pyproject.toml' };
                }
            }
        }
        if (files.includes('requirements.txt')) {
            return { type: 'pip', configFile: 'requirements.txt' };
        }
        if (files.includes('Pipfile')) {
            return { type: 'pip', lockFile: files.includes('Pipfile.lock') ? 'Pipfile.lock' : undefined, configFile: 'Pipfile' };
        }

        // Check for Rust projects
        if (files.includes('Cargo.toml')) {
            return { type: 'cargo', lockFile: files.includes('Cargo.lock') ? 'Cargo.lock' : undefined, configFile: 'Cargo.toml' };
        }

        // Check for Go projects
        if (files.includes('go.mod')) {
            return { type: 'go', lockFile: files.includes('go.sum') ? 'go.sum' : undefined, configFile: 'go.mod' };
        }

        return null;
    } catch (error) {
        console.error('Error detecting project type:', error);
        return null;
    }
}

// Get the install command for a project type
export function getInstallCommand(projectType: ProjectType): { command: string; args: string[] } | null {
    switch (projectType) {
        case 'npm':
            return { command: 'npm', args: ['install'] };
        case 'yarn':
            return { command: 'yarn', args: ['install'] };
        case 'pnpm':
            return { command: 'pnpm', args: ['install'] };
        case 'bun':
            return { command: 'bun', args: ['install'] };
        case 'pip':
            return { command: 'pip', args: ['install', '-r', 'requirements.txt'] };
        case 'poetry':
            return { command: 'poetry', args: ['install'] };
        case 'cargo':
            return { command: 'cargo', args: ['build'] };
        case 'go':
            return { command: 'go', args: ['mod', 'download'] };
        default:
            return null;
    }
}

export interface DependencySetupResult {
    success: boolean;
    projectType: ProjectType;
    output?: string;
    error?: string;
}

// Run dependency installation for a project
export async function runDependencySetup(projectPath: string): Promise<DependencySetupResult> {
    const projectInfo = await detectProjectType(projectPath);

    if (!projectInfo) {
        return {
            success: true,
            projectType: null,
            output: 'No package manager detected, skipping dependency setup',
        };
    }

    const installCmd = getInstallCommand(projectInfo.type);

    if (!installCmd) {
        return {
            success: true,
            projectType: projectInfo.type,
            output: `No install command for project type: ${projectInfo.type}`,
        };
    }

    return new Promise(resolve => {
        const process = spawn(installCmd.command, installCmd.args, {
            cwd: projectPath,
            env: { ...global.process.env },
        });

        let stdout = '';
        let stderr = '';

        process.stdout.on('data', data => {
            stdout += data.toString();
        });

        process.stderr.on('data', data => {
            stderr += data.toString();
        });

        process.on('close', code => {
            if (code === 0) {
                resolve({
                    success: true,
                    projectType: projectInfo.type,
                    output: stdout || `Dependencies installed successfully using ${projectInfo.type}`,
                });
            } else {
                resolve({
                    success: false,
                    projectType: projectInfo.type,
                    error: stderr || `Dependency installation failed with code ${code}`,
                });
            }
        });

        process.on('error', err => {
            resolve({
                success: false,
                projectType: projectInfo.type,
                error: err.message,
            });
        });
    });
}
