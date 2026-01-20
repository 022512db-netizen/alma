// Git Worktree types for frontend

export interface GitWorktree {
    path: string;
    head: string;
    branch: string | null;
    isMain: boolean;
    isLocked: boolean;
}

export interface CreateWorktreeInput {
    branch: string;
    path?: string;
    createBranch?: boolean;
    useWorktrunk?: boolean;
    runSetup?: boolean;
}

export interface WorktrunkStatus {
    isInstalled: boolean;
    installing?: boolean;
    version?: string;
    path?: string;
    error?: string;
}

export type ProjectType = 'npm' | 'yarn' | 'pnpm' | 'bun' | 'pip' | 'poetry' | 'cargo' | 'go' | null;

export interface DependencySetupResult {
    success: boolean;
    projectType: ProjectType;
    output?: string;
    error?: string;
}

export interface CreateWorktreeResponse {
    workspace: {
        id: string;
        path: string;
        name: string;
        isWorktree: boolean;
        parentWorkspaceId: string;
        worktreeBranch: string;
    };
    worktreePath: string;
    branch: string;
    setupResult?: DependencySetupResult;
}
