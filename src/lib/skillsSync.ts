import type { Skill } from '@/types/skill';

export interface SkillsBroadcastMessage {
    type: 'skills_refreshed' | 'skill_updated' | 'skill_deleted';
    data: Skill[] | Skill | { id: string };
    timestamp: string;
}

class SkillsSyncClient {
    private baseURL: string | null = null;
    private skillsSyncWs: WebSocket | null = null;
    private skillsListeners = new Set<(message: SkillsBroadcastMessage) => void>();
    private reconnectTimeout: NodeJS.Timeout | null = null;
    private isConnecting = false;

    async initialize(): Promise<void> {
        if (typeof window !== 'undefined' && window.apiServer) {
            const info = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;

            if (this.baseURL) {
                this.connectSkillsSync();
            }
        }
    }

    private connectSkillsSync() {
        if (!this.baseURL) return;

        // Prevent duplicate connections
        if (this.isConnecting || (this.skillsSyncWs && this.skillsSyncWs.readyState === WebSocket.OPEN)) {
            return;
        }

        this.isConnecting = true;

        const wsURL = this.baseURL.replace('http://', 'ws://').replace('https://', 'wss://');
        this.skillsSyncWs = new WebSocket(`${wsURL}/ws/skills`);

        this.skillsSyncWs.onopen = () => {
            this.isConnecting = false;
            console.log('Skills sync WebSocket connected');
            // Clear any pending reconnection
            if (this.reconnectTimeout) {
                clearTimeout(this.reconnectTimeout);
                this.reconnectTimeout = null;
            }
        };

        this.skillsSyncWs.onmessage = event => {
            try {
                const message = JSON.parse(event.data) as SkillsBroadcastMessage;
                this.handleSkillsSyncMessage(message);
            } catch (error) {
                console.error('Skills sync message error:', error);
            }
        };

        this.skillsSyncWs.onclose = () => {
            this.isConnecting = false;
            console.log('Skills sync WebSocket disconnected');
            // Attempt to reconnect after 3 seconds
            this.scheduleReconnect();
        };

        this.skillsSyncWs.onerror = error => {
            this.isConnecting = false;
            console.error('Skills sync WebSocket error:', error);
        };
    }

    private scheduleReconnect() {
        if (this.reconnectTimeout) return;

        this.reconnectTimeout = setTimeout(() => {
            this.reconnectTimeout = null;
            console.log('Attempting to reconnect skills sync WebSocket...');
            this.connectSkillsSync();
        }, 3000);
    }

    private handleSkillsSyncMessage(message: SkillsBroadcastMessage) {
        // Notify skills listeners about changes
        this.skillsListeners.forEach(listener => {
            try {
                listener(message);
            } catch (error) {
                console.error('Skills listener error:', error);
            }
        });
    }

    // Event listeners for skills changes
    addSkillsListener(callback: (message: SkillsBroadcastMessage) => void): () => void {
        this.skillsListeners.add(callback);
        return () => {
            this.skillsListeners.delete(callback);
        };
    }

    // Cleanup
    disconnect() {
        // Close skills sync WebSocket
        if (this.skillsSyncWs) {
            this.skillsSyncWs.close();
            this.skillsSyncWs = null;
        }

        // Clear reconnection timeout
        if (this.reconnectTimeout) {
            clearTimeout(this.reconnectTimeout);
            this.reconnectTimeout = null;
        }

        // Clear listeners
        this.skillsListeners.clear();
    }
}

export const skillsSyncClient = new SkillsSyncClient();
