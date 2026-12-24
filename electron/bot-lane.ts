/**
 * The hidden thread a bot room's member thinks in ("Room lane · <bot> ·
 * <room>", metadata.botLane {botId, roomThreadId}). It is the room's
 * machinery, never a conversation of the user's: no list, search or count
 * shows one (postmortem 450). Mirrors server-go/internal/botlane, which also
 * keeps lanes out of what is broadcast to clients.
 */
export function isBotLaneThread(t: { metadata?: unknown }): boolean {
    const lane = (t.metadata as Record<string, unknown> | null | undefined)?.botLane;
    return lane !== undefined && lane !== null;
}

/** A row's botLane value, NULL without one; rows without the key are not parsed. */
const mark = (alias: string) =>
    `CASE WHEN instr(${alias}metadata, '"botLane"') > 0 AND json_valid(${alias}metadata) THEN json_extract(${alias}metadata, '$.botLane') END`;

/** WHERE condition that leaves lanes out of a chat_threads query; alias with its dot ("t."), or "". */
export const notBotLaneSql = (alias = ''): string => `(${mark(alias)}) IS NULL`;

/** Every lane's id, for `thread_id NOT IN (…)` where the query reads another table. */
export const BOT_LANE_IDS_SQL = `SELECT id FROM chat_threads WHERE (${mark('')}) IS NOT NULL`;
