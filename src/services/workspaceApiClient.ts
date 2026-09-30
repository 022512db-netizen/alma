import type { APIServerInfo } from '@/types';
import type { GitStatus, GitCommit, GitCommitDetail, GitBranch, GitStash, GitRemote } from '@/types/git';
import type { GitWorktree, CreateWorktreeInput, CreateWorktreeResponse, WorktrunkStatus } from '@/types/worktree';
import { fetchWithTimeout } from './fetchWithTimeout';
import type {
    GitHubStatus,
    PRInfo,
    CreatePRInput,
    MergePRInput,
    ConflictedFile,
    ConflictResolutionResult,
    RebaseStatus,
    RebaseResult,
    WorktreeCleanupAction,
} from '@/types/github';

export interface Workspace {
    id: string;
    path: string;
    name: string;
    /** User-picked emoji shown in place of the name's first letter (null = letter). */
    icon?: string | null;
    /** Set when the project lives on an SSH remote host (null/undefined = local). */
    remoteHostId?: string | null;
    isTemporary: boolean;
    showInList: boolean;
    isSession?: boolean; // Codex-style per-chat session workspace with outputs/work/tmp scaffold
    // Worktree fields
    isWorktree?: boolean;
    parentWorkspaceId?: string | null;
    worktreeBranch?: string | null;
    prNumber?: number | null;
    prUrl?: string | null;
    prState?: 'OPEN' | 'MERGED' | 'CLOSED' | null;
    prBaseBranch?: string | null;
    autoWorktree?: boolean;
    autoWorktreeBaseBranch?: string | null;
    createdAt: string;
    updatedAt: string;
    threadCount?: number;
    /** The built-in default project (list responses only); it cannot be deleted. */
    isDefault?: boolean;
    /** Set on a deleted project whose threads are kept hidden (only listed with includeArchived). */
    archivedAt?: string | null;
    /** Project card JSON (see ProjectCard) — present on the raw row; use getProjectCard() for the parsed form. */
    projectCard?: string | null;
    projectConfig?: string | null;
}

export interface ProjectResumePointer {
    uri: string;
    label: string;
    note?: string;
}

export interface ProjectCardProposal {
    brief?: string;
    focus?: string;
    resume?: ProjectResumePointer[];
    reason: string;
    proposedAt: string;
    source?: string;
}

export interface ProjectCard {
    brief: string;
    focus: string;
    resume: ProjectResumePointer[];
    updatedAt?: string;
    confirmedAt?: string;
    proposal?: ProjectCardProposal;
}

/** One turn of the card-scoped consultation (see electron/projectCardConsult.ts). */
export interface ProjectConsultMessage {
    id: string;
    role: 'user' | 'assistant';
    content: string;
    at: string;
    model?: string;
}

export interface ProjectConsultTranscript {
    version: 1;
    messages: ProjectConsultMessage[];
    summary?: { text: string; throughId: string; count: number; at: string };
}

export interface ProjectConsultOption {
    value: string;
    label?: string;
    hint?: string;
}

export interface ProjectConsultAsk {
    question: string;
    model?: string;
    draft: {
        card?: { brief: string; focus: string; resume: ProjectResumePointer[] };
        cardDirty?: boolean;
        config?: Partial<ProjectConfig> | null;
    };
    options: {
        models?: ProjectConsultOption[];
        agents?: ProjectConsultOption[];
        skills?: ProjectConsultOption[];
        tools?: ProjectConsultOption[];
        mcpServers?: ProjectConsultOption[];
    };
}

export interface ProjectConfig {
    preferredAgents?: string[];
    preferredSkills?: string[];
    defaultModel?: string;
    defaultReasoningEffort?: string;
    restricted?: { tools?: string[]; mcpServers?: string[]; models?: string[]; agents?: string[]; skills?: string[] };
    completionTemplates?: Array<{ name: string; condition: string }>;
    updatedAt?: string;
}

export interface PinnedReference {
    uri: string;
    label: string;
}

export interface CreateWorkspaceInput {
    path: string;
    name: string;
    isTemporary?: boolean;
    remoteHostId?: string | null;
}

export interface RemoteHostStatus {
    state: 'unknown' | 'connected' | 'error';
    checkedAt: string | null;
    latencyMs?: number;
    error?: string;
}

export interface RemoteHost {
    id: string;
    name: string;
    sshTarget: string;
    port?: number | null;
    identityFile?: string | null;
    source: 'manual' | 'ssh_config';
    createdAt: string;
    updatedAt: string;
    status?: RemoteHostStatus;
    workspaceCount?: number;
}

export interface SshConfigHost {
    alias: string;
    hostname?: string;
    user?: string;
    port?: number;
}

export interface RemoteDirEntry {
    name: string;
    isDirectory: boolean;
}

export interface RemoteBrowseResult {
    path: string;
    parent: string | null;
    entries: RemoteDirEntry[];
}

export interface InstalledApp {
    name: string;
    path: string;
}

export interface UpdateWorkspaceInput {
    name?: string;
    icon?: string | null;
    showInList?: boolean;
    autoWorktree?: boolean;
    autoWorktreeBaseBranch?: string | null;
}

export interface PresentationPreviewResponse {
    slideUrls: string[];
    slideCount: number;
    width: number;
    height: number;
    cacheHit: boolean;
}

export interface PresentationElementModel {
    id: string;
    type: string;
    label: string;
    x: number;
    y: number;
    w: number;
    h: number;
    zIndex: number;
    parentElementId?: string;
    chartPoint?: {
        chartElementId: string;
        seriesIndex: number;
        pointIndex: number;
        seriesName: string;
        category: string;
        value: number;
        seriesColor?: string;
        pointColor?: string | null;
    };
}

export interface PresentationModel {
    id: string;
    revision: number;
    title: string;
    layout: 'wide' | 'standard';
    statePath: string;
    slides: Array<{ id: string; index: number; elements: PresentationElementModel[] }>;
}

class WorkspaceAPIClient {
    private baseURL: string | null = null;

    async initialize(): Promise<void> {
        if (typeof window !== 'undefined' && window.apiServer) {
            const info: APIServerInfo = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;
        }
    }

    private async request<T>(endpoint: string, options: RequestInit = {}, timeoutMs?: number): Promise<T> {
        if (!this.baseURL) {
            await this.initialize();
        }

        if (!this.baseURL) {
            throw new Error('API server not available');
        }

        const url = `${this.baseURL}${endpoint}`;
        const response = await fetchWithTimeout(
            url,
            {
                headers: {
                    'Content-Type': 'application/json',
                    ...options.headers,
                },
                ...options,
            },
            timeoutMs
        );

        if (!response.ok) {
            const error = await response.json().catch(() => ({ error: 'Network error' }));
            const err = new Error(error.error || `HTTP ${response.status}`) as Error & { data?: Record<string, unknown>; status?: number };
            err.data = error;
            err.status = response.status;
            throw err;
        }

        const contentType = response.headers.get('content-type');
        if (response.status === 204 || !contentType?.includes('application/json')) {
            return null as T;
        }

        return response.json();
    }

    // Workspace CRUD
    async getWorkspaces(options?: { includeHiddenTemporary?: boolean; includeWorktrees?: boolean; includeArchived?: boolean }): Promise<Workspace[]> {
        const params = new URLSearchParams();
        if (options?.includeArchived) {
            params.set('includeArchived', 'true');
        }
        if (options?.includeHiddenTemporary) {
            params.set('includeHiddenTemporary', 'true');
        }
        if (options?.includeWorktrees) {
            params.set('includeWorktrees', 'true');
        }
        const queryString = params.toString();
        const endpoint = queryString ? `/api/workspaces?${queryString}` : '/api/workspaces';
        return this.request<Workspace[]>(endpoint);
    }

    async getWorkspace(id: string): Promise<Workspace> {
        return this.request<Workspace>(`/api/workspaces/${id}`);
    }

    async createWorkspace(data: CreateWorkspaceInput): Promise<Workspace> {
        return this.request<Workspace>('/api/workspaces', {
            method: 'POST',
            body: JSON.stringify(data),
        });
    }

    async updateWorkspace(id: string, data: UpdateWorkspaceInput): Promise<Workspace> {
        return this.request<Workspace>(`/api/workspaces/${id}`, {
            method: 'PUT',
            body: JSON.stringify(data),
        });
    }

    /** Apps installed on this computer, for picking one's icon as a project icon. */
    async getInstalledApps(): Promise<{ supported: boolean; apps: InstalledApp[] }> {
        return this.request<{ supported: boolean; apps: InstalledApp[] }>('/api/system/installed-apps', {}, 30_000);
    }

    /** URL of an installed app's icon (64px PNG); pass an app path from getInstalledApps. */
    async getInstalledAppIconUrl(appPath: string): Promise<string> {
        if (!this.baseURL) {
            await this.initialize();
        }
        return `${this.baseURL}/api/system/installed-apps/icon?path=${encodeURIComponent(appPath)}`;
    }

    /** A website's icon as a data URL (64px); rejects when the site has none that can be read. */
    async getSiteIcon(url: string): Promise<string> {
        const { dataUrl } = await this.request<{ dataUrl: string }>(`/api/system/site-icon?url=${encodeURIComponent(url)}`, {}, 30_000);
        return dataUrl;
    }

    async deleteWorkspace(id: string): Promise<void> {
        await this.request(`/api/workspaces/${id}`, {
            method: 'DELETE',
        });
    }

    // Remote hosts (SSH targets for remote projects)
    async getRemoteHosts(): Promise<RemoteHost[]> {
        return this.request<RemoteHost[]>('/api/remote-hosts');
    }

    async getSshConfigHosts(): Promise<SshConfigHost[]> {
        return this.request<SshConfigHost[]>('/api/remote-hosts/ssh-config');
    }

    async createRemoteHost(data: {
        name?: string;
        sshTarget: string;
        port?: number;
        identityFile?: string;
        source?: 'manual' | 'ssh_config';
    }): Promise<RemoteHost> {
        return this.request<RemoteHost>('/api/remote-hosts', {
            method: 'POST',
            body: JSON.stringify(data),
        });
    }

    async deleteRemoteHost(id: string): Promise<void> {
        await this.request(`/api/remote-hosts/${id}`, { method: 'DELETE' });
    }

    async getPinnedReferences(workspaceId: string): Promise<{ own: PinnedReference[]; effective: PinnedReference[] }> {
        return this.request(`/api/workspaces/${workspaceId}/pinned-references`);
    }

    async setPinnedReferences(workspaceId: string, pins: PinnedReference[]): Promise<{ own: PinnedReference[]; effective: PinnedReference[] }> {
        return this.request(`/api/workspaces/${workspaceId}/pinned-references`, {
            method: 'PUT',
            body: JSON.stringify({ pins }),
        });
    }

    async testRemoteHost(
        id: string
    ): Promise<{ ok: boolean; latencyMs: number; info?: { home: string; platform: string; hostname?: string }; error?: string }> {
        return this.request(`/api/remote-hosts/${id}/test`, { method: 'POST' });
    }

    async browseRemoteHost(id: string, path?: string): Promise<RemoteBrowseResult> {
        const query = path ? `?path=${encodeURIComponent(path)}` : '';
        return this.request(`/api/remote-hosts/${id}/browse${query}`);
    }

    // Workspace file operations (for artifact sidebar)
    async getWorkspaceFiles(workspaceId: string, options?: { showHiddenFiles?: boolean }): Promise<{ files: FileTreeNode[]; workspacePath: string }> {
        const params = new URLSearchParams();
        if (options?.showHiddenFiles) {
            params.set('showHiddenFiles', 'true');
        }
        const query = params.toString();
        return this.request(`/api/workspaces/${workspaceId}/files${query ? `?${query}` : ''}`);
    }

    async getWorkspaceFileContent(workspaceId: string, filePath: string, options?: { maxBytes?: number }): Promise<FileContentResponse> {
        // Encode each path segment separately to preserve slashes for wildcard route matching
        const encodedPath = filePath
            .split('/')
            .map(segment => encodeURIComponent(segment))
            .join('/');
        const query = options?.maxBytes !== undefined ? `?maxBytes=${options.maxBytes}` : '';
        return this.request(`/api/workspaces/${workspaceId}/files/${encodedPath}${query}`);
    }

    /** Overwrite a workspace text file (file preview's edit mode). */
    async saveWorkspaceFileContent(workspaceId: string, filePath: string, content: string): Promise<{ success: boolean; bytes: number }> {
        const encodedPath = filePath
            .split('/')
            .map(segment => encodeURIComponent(segment))
            .join('/');
        return this.request(`/api/workspaces/${workspaceId}/files/${encodedPath}`, {
            method: 'PUT',
            body: JSON.stringify({ content }),
        });
    }

    async getBinaryFileUrl(workspaceId: string, filePath: string): Promise<string> {
        if (!this.baseURL) {
            await this.initialize();
        }
        const encodedPath = filePath
            .split('/')
            .map(segment => encodeURIComponent(segment))
            .join('/');
        return `${this.baseURL}/api/workspaces/${workspaceId}/files-binary/${encodedPath}`;
    }

    async getPresentationPreview(
        input: {
            workspaceId?: string;
            filePath: string;
            isExternal: boolean;
            slideIndex?: number;
            previewSessionId?: string;
        },
        signal?: AbortSignal
    ): Promise<PresentationPreviewResponse> {
        const result = await this.request<{
            imagePaths: string[];
            slideCount: number;
            width: number;
            height: number;
            cacheHit: boolean;
        }>('/api/presentations/preview', { method: 'POST', body: JSON.stringify(input), signal }, 160_000);
        const slideUrls = await Promise.all(result.imagePaths.map(imagePath => this.getExternalFileUrl(imagePath)));
        return { ...result, slideUrls };
    }

    async getPresentationModel(
        input: {
            workspaceId: string;
            filePath: string;
            isExternal: boolean;
            presentationId?: string;
        },
        signal?: AbortSignal
    ): Promise<PresentationModel | null> {
        const result = await this.request<{ presentation: PresentationModel | null }>('/api/presentations/model', {
            method: 'POST',
            body: JSON.stringify(input),
            signal,
        });
        return result.presentation;
    }

    /** Read text content of an arbitrary absolute file (agent outputs outside the workspace). */
    async getProjectCard(workspaceId: string): Promise<{ card: ProjectCard | null; config: ProjectConfig | null }> {
        return this.request(`/api/workspaces/${workspaceId}/project-card`);
    }

    async saveProjectCard(workspaceId: string, card: { brief: string; focus: string; resume: ProjectResumePointer[] }): Promise<{ card: ProjectCard }> {
        return this.request(`/api/workspaces/${workspaceId}/project-card`, { method: 'PUT', body: JSON.stringify(card) });
    }

    /** `fromConsult` also feeds the consult pane's conversation to the drafter. */
    async draftProjectCard(workspaceId: string, hint: string, opts?: { fromConsult?: boolean }): Promise<{ card: ProjectCard }> {
        return this.request(
            `/api/workspaces/${workspaceId}/project-card/draft`,
            {
                method: 'POST',
                body: JSON.stringify({ hint, fromConsult: opts?.fromConsult === true }),
            },
            150_000
        );
    }

    async resolveProjectCardProposal(workspaceId: string, accept: boolean): Promise<{ card: ProjectCard }> {
        return this.request(`/api/workspaces/${workspaceId}/project-card/resolve-proposal`, { method: 'POST', body: JSON.stringify({ accept }) });
    }

    async saveProjectConfig(workspaceId: string, config: ProjectConfig): Promise<{ config: ProjectConfig }> {
        return this.request(`/api/workspaces/${workspaceId}/project-config`, { method: 'PUT', body: JSON.stringify(config) });
    }

    async getProjectConsult(workspaceId: string): Promise<{ transcript: ProjectConsultTranscript; file: string }> {
        return this.request(`/api/workspaces/${workspaceId}/project-card/consult`);
    }

    /** Ask the card consultant; the answer may take a while on a slow model. */
    async askProjectConsult(workspaceId: string, ask: ProjectConsultAsk): Promise<{ answer: ProjectConsultMessage; transcript: ProjectConsultTranscript }> {
        return this.request(`/api/workspaces/${workspaceId}/project-card/consult`, { method: 'POST', body: JSON.stringify(ask) }, 150_000);
    }

    async clearProjectConsult(workspaceId: string): Promise<{ transcript: ProjectConsultTranscript }> {
        return this.request(`/api/workspaces/${workspaceId}/project-card/consult`, { method: 'DELETE' });
    }

    async getExternalFileContent(absolutePath: string, options?: { maxBytes?: number }): Promise<FileContentResponse> {
        const maxBytesParam = options?.maxBytes !== undefined ? `&maxBytes=${options.maxBytes}` : '';
        return this.request(`/api/files-abs?path=${encodeURIComponent(absolutePath)}${maxBytesParam}`);
    }

    /** Resolve a gallery-cache attachment URL to its on-disk absolute path (for sidebar preview). Null if unresolvable. */
    async resolveAttachmentPath(url: string): Promise<string | null> {
        try {
            const res = await this.request<{ path?: string }>(`/api/attachments/resolve-path?url=${encodeURIComponent(url)}`);
            return res?.path ?? null;
        } catch {
            return null;
        }
    }

    /** URL for streaming an arbitrary absolute file's bytes (binary preview outside the workspace). */
    async getExternalFileUrl(absolutePath: string): Promise<string> {
        if (!this.baseURL) {
            await this.initialize();
        }
        return `${this.baseURL}/api/files-abs-binary?path=${encodeURIComponent(absolutePath)}`;
    }

    async touchFile(workspaceId: string, filePath: string): Promise<{ created: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/files/touch`, {
            method: 'POST',
            body: JSON.stringify({ filePath }),
        });
    }

    async createDirectory(workspaceId: string, dirPath: string): Promise<{ success: boolean; path: string }> {
        return this.request(`/api/workspaces/${workspaceId}/files/mkdir`, {
            method: 'POST',
            body: JSON.stringify({ dirPath }),
        });
    }

    async renameFile(workspaceId: string, oldPath: string, newName: string): Promise<{ success: boolean; newPath: string }> {
        return this.request(`/api/workspaces/${workspaceId}/files/rename`, {
            method: 'POST',
            body: JSON.stringify({ oldPath, newName }),
        });
    }

    async copyFile(workspaceId: string, sourcePath: string, destinationPath: string): Promise<{ success: boolean; destinationPath: string }> {
        return this.request(`/api/workspaces/${workspaceId}/files/copy`, {
            method: 'POST',
            body: JSON.stringify({ sourcePath, destinationPath }),
        });
    }

    async moveFile(workspaceId: string, sourcePath: string, destinationPath: string): Promise<{ success: boolean; destinationPath: string }> {
        return this.request(`/api/workspaces/${workspaceId}/files/move`, {
            method: 'POST',
            body: JSON.stringify({ sourcePath, destinationPath }),
        });
    }

    async deleteFile(workspaceId: string, filePath: string): Promise<{ success: boolean }> {
        const encodedPath = filePath
            .split('/')
            .map(segment => encodeURIComponent(segment))
            .join('/');
        return this.request(`/api/workspaces/${workspaceId}/files/${encodedPath}`, {
            method: 'DELETE',
        });
    }

    // Preview server operations
    async startPreview(workspaceId: string, entryFile?: string, options: { staticOnly?: boolean } = {}): Promise<PreviewServerInfo> {
        return this.request(`/api/workspaces/${workspaceId}/preview/start`, {
            method: 'POST',
            body: JSON.stringify({ entryFile, staticOnly: options.staticOnly }),
        });
    }

    async stopPreview(workspaceId: string): Promise<void> {
        await this.request(`/api/workspaces/${workspaceId}/preview/stop`, { method: 'POST' });
    }

    async getPreviewStatus(workspaceId: string): Promise<PreviewServerInfo> {
        return this.request(`/api/workspaces/${workspaceId}/preview/status`);
    }

    async getPreviewHtmlFiles(workspaceId: string): Promise<{ htmlFiles: string[] }> {
        return this.request(`/api/workspaces/${workspaceId}/preview/html-files`);
    }

    // Terminal operations
    async createTerminal(workspaceId: string, threadId: string | null, name?: string): Promise<{ sessionId: string }> {
        return this.request('/api/terminal/create', {
            method: 'POST',
            body: JSON.stringify({ workspaceId, threadId, name }),
        });
    }

    async killTerminal(sessionId: string): Promise<void> {
        await this.request(`/api/terminal/${sessionId}`, { method: 'DELETE' });
    }

    async sendTerminalInput(sessionId: string, data: string): Promise<void> {
        await this.request(`/api/terminal/${sessionId}/input`, {
            method: 'POST',
            body: JSON.stringify({ data }),
        });
    }

    async getTerminalSessions(params: {
        workspaceId?: string;
        threadId?: string;
    }): Promise<{ sessions: Array<{ id: string; workspaceId: string; threadId: string | null; name: string; createdAt: string }> }> {
        const query = new URLSearchParams();
        if (params.threadId) query.set('threadId', params.threadId);
        if (params.workspaceId) query.set('workspaceId', params.workspaceId);
        const queryString = query.toString();
        return this.request(`/api/terminal/sessions${queryString ? `?${queryString}` : ''}`);
    }

    // Get WebSocket base URL
    async getWsBaseUrl(): Promise<string> {
        if (!this.baseURL) {
            await this.initialize();
        }
        if (!this.baseURL) {
            return 'ws://localhost:23001';
        }
        return this.baseURL.replace('http://', 'ws://').replace('https://', 'wss://');
    }

    // Git operations
    async getGitStatus(workspaceId: string, options?: { fetch?: boolean }): Promise<GitStatus> {
        const params = new URLSearchParams();
        if (options?.fetch) {
            params.set('fetch', 'true');
        }
        const query = params.toString();
        return this.request(`/api/workspaces/${workspaceId}/git/status${query ? `?${query}` : ''}`);
    }

    async isGitRepo(workspaceId: string): Promise<{ isGitRepo: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/is-repo`);
    }

    async initGitRepo(workspaceId: string): Promise<{ success: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/init`, {
            method: 'POST',
        });
    }

    async stageFiles(workspaceId: string, paths: string[]): Promise<{ success: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/stage`, {
            method: 'POST',
            body: JSON.stringify({ paths }),
        });
    }

    async unstageFiles(workspaceId: string, paths: string[]): Promise<{ success: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/unstage`, {
            method: 'POST',
            body: JSON.stringify({ paths }),
        });
    }

    async stageAllFiles(workspaceId: string): Promise<{ success: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/stage-all`, {
            method: 'POST',
        });
    }

    async unstageAllFiles(workspaceId: string): Promise<{ success: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/unstage-all`, {
            method: 'POST',
        });
    }

    async discardChanges(workspaceId: string, paths: string[]): Promise<{ success: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/discard`, {
            method: 'POST',
            body: JSON.stringify({ paths }),
        });
    }

    async getGitDiff(workspaceId: string, path?: string, staged?: boolean): Promise<{ diff: string }> {
        const params = new URLSearchParams();
        if (path) params.set('path', path);
        if (staged !== undefined) params.set('staged', String(staged));
        const queryString = params.toString();
        const endpoint = queryString ? `/api/workspaces/${workspaceId}/git/diff?${queryString}` : `/api/workspaces/${workspaceId}/git/diff`;
        return this.request(endpoint);
    }

    async getGitDiffStats(workspaceId: string): Promise<{ additions: number; deletions: number; filesChanged: number }> {
        return this.request(`/api/workspaces/${workspaceId}/git/diff-stats`);
    }

    async createCommit(workspaceId: string, message: string): Promise<GitCommit> {
        return this.request(`/api/workspaces/${workspaceId}/git/commit`, {
            method: 'POST',
            body: JSON.stringify({ message }),
        });
    }

    async getGitLog(workspaceId: string, limit: number = 50, skip: number = 0): Promise<{ commits: GitCommit[] }> {
        return this.request(`/api/workspaces/${workspaceId}/git/log?limit=${limit}&skip=${skip}`);
    }

    async getCommitDetail(workspaceId: string, hash: string): Promise<GitCommitDetail> {
        return this.request(`/api/workspaces/${workspaceId}/git/commit/${hash}`);
    }

    async getGitBranches(workspaceId: string): Promise<{ branches: GitBranch[] }> {
        return this.request(`/api/workspaces/${workspaceId}/git/branches`);
    }

    async checkoutBranch(workspaceId: string, branch: string): Promise<{ success: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/checkout`, {
            method: 'POST',
            body: JSON.stringify({ branch }),
        });
    }

    async createBranch(workspaceId: string, name: string, checkout: boolean = true): Promise<{ success: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/create-branch`, {
            method: 'POST',
            body: JSON.stringify({ name, checkout }),
        });
    }

    async deleteBranch(workspaceId: string, name: string, force: boolean = false): Promise<{ success: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/branch`, {
            method: 'DELETE',
            body: JSON.stringify({ name, force }),
        });
    }

    async getGitRemotes(workspaceId: string): Promise<{ remotes: GitRemote[] }> {
        return this.request(`/api/workspaces/${workspaceId}/git/remotes`);
    }

    async gitPush(workspaceId: string, remote?: string, branch?: string, setUpstream?: boolean): Promise<{ success: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/push`, {
            method: 'POST',
            body: JSON.stringify({ remote, branch, setUpstream }),
        });
    }

    async gitPull(workspaceId: string, remote?: string, branch?: string): Promise<{ success: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/pull`, {
            method: 'POST',
            body: JSON.stringify({ remote, branch }),
        });
    }

    async gitFetch(workspaceId: string, remote?: string, prune?: boolean): Promise<{ success: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/fetch`, {
            method: 'POST',
            body: JSON.stringify({ remote, prune }),
        });
    }

    async getGitStashes(workspaceId: string): Promise<{ stashes: GitStash[] }> {
        return this.request(`/api/workspaces/${workspaceId}/git/stash`);
    }

    async gitStashPush(workspaceId: string, message?: string): Promise<{ success: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/stash/push`, {
            method: 'POST',
            body: JSON.stringify({ message }),
        });
    }

    async gitStashPop(workspaceId: string, index?: number): Promise<{ success: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/stash/pop`, {
            method: 'POST',
            body: JSON.stringify({ index }),
        });
    }

    async gitStashApply(workspaceId: string, index?: number): Promise<{ success: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/stash/apply`, {
            method: 'POST',
            body: JSON.stringify({ index }),
        });
    }

    async gitStashDrop(workspaceId: string, index?: number): Promise<{ success: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/stash/drop`, {
            method: 'POST',
            body: JSON.stringify({ index }),
        });
    }

    async generateCommitMessage(workspaceId: string): Promise<{ message: string }> {
        return this.request(`/api/workspaces/${workspaceId}/git/generate-commit-message`, {
            method: 'POST',
        });
    }

    // Git worktree operations
    async getWorktrees(workspaceId: string): Promise<{ worktrees: GitWorktree[] }> {
        return this.request(`/api/workspaces/${workspaceId}/git/worktrees`);
    }

    async createWorktree(workspaceId: string, input: CreateWorktreeInput): Promise<CreateWorktreeResponse> {
        return this.request(`/api/workspaces/${workspaceId}/git/worktrees`, {
            method: 'POST',
            body: JSON.stringify(input),
        });
    }

    async deleteWorktree(workspaceId: string, worktreePath: string, options?: { force?: boolean; deleteWorkspace?: boolean }): Promise<{ success: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/worktrees`, {
            method: 'DELETE',
            body: JSON.stringify({
                worktreePath,
                force: options?.force ?? false,
                deleteWorkspace: options?.deleteWorkspace ?? true,
            }),
        });
    }

    // Worktrunk status and installation
    async getWorktrunkStatus(): Promise<WorktrunkStatus> {
        return this.request('/api/worktrunk/status');
    }

    async installWorktrunk(options?: { version?: string; forceReinstall?: boolean }): Promise<WorktrunkStatus> {
        return this.request('/api/worktrunk/install', {
            method: 'POST',
            body: JSON.stringify(options || {}),
        });
    }

    // GitHub workflow operations
    async getGitHubStatus(): Promise<GitHubStatus> {
        return this.request('/api/github/status');
    }

    async getWorkspacePR(workspaceId: string): Promise<PRInfo | null> {
        return this.request(`/api/workspaces/${workspaceId}/github/pr`);
    }

    async createWorkspacePR(workspaceId: string, input: CreatePRInput): Promise<PRInfo> {
        return this.request(`/api/workspaces/${workspaceId}/github/pr`, {
            method: 'POST',
            body: JSON.stringify(input),
        });
    }

    async mergeWorkspacePR(workspaceId: string, input?: MergePRInput): Promise<{ success: boolean; error?: string }> {
        return this.request(`/api/workspaces/${workspaceId}/github/pr/merge`, {
            method: 'POST',
            body: JSON.stringify(input || {}),
        });
    }

    async closeWorkspacePR(workspaceId: string): Promise<{ success: boolean; error?: string }> {
        return this.request(`/api/workspaces/${workspaceId}/github/pr/close`, {
            method: 'POST',
        });
    }

    async getCILogs(workspaceId: string): Promise<{ logs: string; runId?: number; filePath: string; error?: string }> {
        return this.request(`/api/workspaces/${workspaceId}/github/ci-logs`);
    }

    // Rebase operations
    async getRebaseStatus(workspaceId: string): Promise<RebaseStatus> {
        return this.request(`/api/workspaces/${workspaceId}/git/rebase`);
    }

    async startRebase(workspaceId: string, onto?: string): Promise<RebaseResult> {
        return this.request(`/api/workspaces/${workspaceId}/git/rebase`, {
            method: 'POST',
            body: JSON.stringify({ onto }),
        });
    }

    async continueRebase(workspaceId: string): Promise<RebaseResult> {
        return this.request(`/api/workspaces/${workspaceId}/git/rebase/continue`, {
            method: 'POST',
        });
    }

    async abortRebase(workspaceId: string): Promise<{ success: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/rebase/abort`, {
            method: 'POST',
        });
    }

    // Conflict resolution
    async getConflictedFiles(workspaceId: string): Promise<{ files: ConflictedFile[] }> {
        return this.request(`/api/workspaces/${workspaceId}/git/conflicts`);
    }

    async resolveConflictWithAI(
        workspaceId: string,
        filePath: string,
        context?: { prTitle?: string; prDescription?: string }
    ): Promise<ConflictResolutionResult> {
        return this.request(`/api/workspaces/${workspaceId}/git/conflicts/resolve-ai`, {
            method: 'POST',
            body: JSON.stringify({ filePath, context }),
        });
    }

    async resolveAllConflictsWithAI(
        workspaceId: string,
        context?: { prTitle?: string; prDescription?: string }
    ): Promise<{ results: ConflictResolutionResult[]; allResolved: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/git/conflicts/resolve-all-ai`, {
            method: 'POST',
            body: JSON.stringify({ context }),
        });
    }

    // Worktree cleanup after merge
    async cleanupWorktreeAfterMerge(workspaceId: string, action: WorktreeCleanupAction): Promise<{ success: boolean; action: WorktreeCleanupAction }> {
        return this.request(`/api/workspaces/${workspaceId}/worktree/cleanup`, {
            method: 'POST',
            body: JSON.stringify({ action }),
        });
    }
}

export interface FileTreeNode {
    name: string;
    path: string;
    type: 'file' | 'directory';
    children?: FileTreeNode[];
    size?: number;
    modifiedAt?: string;
}

export interface FileContentResponse {
    content: string;
    language: string;
    path: string;
    /** Byte size of the file on disk (added alongside the large-file guard). */
    size?: number;
    /** True when the file is over the preview limit and was not read (content is empty). */
    tooLarge?: boolean;
    /** True when only the leading slice of the file was read. */
    truncated?: boolean;
}

export interface PreviewServerInfo {
    port?: number;
    url?: string;
    status: 'stopped' | 'installing' | 'starting' | 'running' | 'error';
    projectType?: string;
    lastError?: string;
    /** Real-time log output during install/start */
    logOutput?: string;
}

export const workspaceApiClient = new WorkspaceAPIClient();
