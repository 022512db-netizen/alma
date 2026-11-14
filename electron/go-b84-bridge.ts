// go-bridge(b84): GET /api/refs/search (server-go/PLAN.md "B84"). The Go
// server runs the reference search over the database; what lives only in this
// process comes back from one read-only op:
//
// POST /__alma_go/refs-search-runtime {want: [...]} →
//   skills:   the loaded skills that are enabled (cold-loaded as loadedSkills does)
//   mcp:      listMcpServers() with each server's tools
//   memory:   whether memoryService answers (getAllMemories would not throw)
//   timeZone: Intl's default time zone (naturalDateRange's default)

import type express from 'express';

export interface RefsSearchRuntimeDeps {
    skills: () => Promise<Array<{ name: string; description: string; source: string; enabled: boolean }>>;
    mcpServers: () => Array<{ id: string; name: string; status: string; enabled: boolean; description?: string | null }>;
    mcpTools: (serverName: string) => Array<{ name: string; description?: string }>;
    memoryReady: () => boolean;
    timeZone: () => string;
}

async function defaultDeps(): Promise<RefsSearchRuntimeDeps> {
    const [{ skillsManager }, { listMcpServers }, { mcpClientManager }, { memoryService }] = await Promise.all([
        import('./skills/skillsManager'),
        import('./references/providers'),
        import('./mcp-client'),
        import('./memory-service'),
    ]);
    return {
        skills: async () => {
            if (skillsManager.getAllSkills().length === 0) await skillsManager.loadSkills();
            return skillsManager.getAllSkills();
        },
        mcpServers: listMcpServers,
        mcpTools: name => mcpClientManager.getServerTools(name),
        memoryReady: () => {
            try {
                memoryService.getMemoryCount();
                return true;
            } catch {
                return false;
            }
        },
        timeZone: () => Intl.DateTimeFormat().resolvedOptions().timeZone,
    };
}

export function registerB84GoBridge(
    app: express.Express,
    authorized: (req: express.Request) => boolean,
    deps?: RefsSearchRuntimeDeps
): void {
    app.post('/__alma_go/refs-search-runtime', async (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const want = (req.body ?? {}).want;
        if (!Array.isArray(want) || want.some(w => typeof w !== 'string')) return res.status(400).end();
        try {
            const d = deps ?? (await defaultDeps());
            const out: Record<string, unknown> = {};
            if (want.includes('skills')) {
                out.skills = (await d.skills()).filter(s => s.enabled).map(s => ({ name: s.name, description: s.description, source: s.source }));
            }
            if (want.includes('mcp')) {
                out.mcp = d.mcpServers().map(s => ({
                    id: s.id,
                    name: s.name,
                    status: s.status,
                    enabled: s.enabled,
                    description: s.description ?? null,
                    tools: d.mcpTools(s.name).map(t => ({ name: t.name, description: t.description ?? null })),
                }));
            }
            if (want.includes('memory')) out.memory = d.memoryReady();
            if (want.includes('timeZone')) out.timeZone = d.timeZone();
            res.json(out);
        } catch (e) {
            res.status(500).json({ error: String(e) });
        }
    });
}
