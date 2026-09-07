import type { Skill, UpdateSkillInput, SkillsResponse, SkillsPathResponse } from '@/types/skill';
import type { APIServerInfo } from '@/types';
import { fetchWithTimeout } from './fetchWithTimeout';

class SkillsAPIClient {
    private baseURL: string | null = null;

    async initialize(): Promise<void> {
        if (typeof window !== 'undefined' && window.apiServer) {
            const info: APIServerInfo = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;
        }
    }

    private async request<T>(endpoint: string, options: RequestInit = {}): Promise<T> {
        if (!this.baseURL) {
            await this.initialize();
        }

        if (!this.baseURL) {
            throw new Error('API server not available');
        }

        const url = `${this.baseURL}${endpoint}`;
        const response = await fetchWithTimeout(url, {
            headers: {
                'Content-Type': 'application/json',
                ...options.headers,
            },
            ...options,
        });

        if (!response.ok) {
            const error = await response.json().catch(() => ({ error: 'Network error' }));
            throw new Error(error.error || `HTTP ${response.status}`);
        }

        const contentType = response.headers.get('content-type');
        if (response.status === 204 || !contentType?.includes('application/json')) {
            return null as T;
        }

        return response.json();
    }

    // Skills CRUD
    async getSkills(workspacePath?: string): Promise<Skill[]> {
        const query = workspacePath ? `?workspacePath=${encodeURIComponent(workspacePath)}` : '';
        const response = await this.request<SkillsResponse>(`/api/skills${query}`);
        return response.skills;
    }

    async getSkill(id: string): Promise<Skill> {
        return this.request<Skill>(`/api/skills/${id}`);
    }

    async updateSkill(id: string, data: UpdateSkillInput): Promise<Skill> {
        return this.request<Skill>(`/api/skills/${id}`, {
            method: 'PUT',
            body: JSON.stringify(data),
        });
    }

    async deleteSkill(id: string): Promise<void> {
        await this.request(`/api/skills/${id}`, {
            method: 'DELETE',
        });
    }

    async refreshSkills(workspacePath?: string): Promise<Skill[]> {
        const response = await this.request<SkillsResponse>('/api/skills/refresh', {
            method: 'POST',
            body: JSON.stringify({ workspacePath }),
        });
        return response.skills;
    }

    async getSkillsPath(): Promise<string> {
        const response = await this.request<SkillsPathResponse>('/api/skills-path');
        return response.personalPath;
    }
}

export const skillsApiClient = new SkillsAPIClient();
