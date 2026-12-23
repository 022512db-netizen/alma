import { describe, expect, it } from 'vitest';
import { withBashCallEnv } from './bashCallEnv';
import { bashTool } from './bash';
import { bashOutputTool } from './bashOutput';

const opts = { toolCallId: 'c1', messages: [] } as any;
const show = 'echo "[$ALMA_BOT_ID|$ALMA_TURN_TOKEN|$ALMA_ROOM_ID]"';
const env = { ALMA_BOT_ID: 'nova', ALMA_TURN_TOKEN: 'tok', ALMA_ROOM_ID: 'r1' };

describe.skipIf(process.platform === 'win32')("a Bash call Node runs for a bot's turn", () => {
    it('carries the bot and its token', async () => {
        const out = (await withBashCallEnv(env, () => bashTool.execute!({ command: show, description: 'd', run_in_background: false }, opts))) as any;
        expect(out.stdout.trim()).toBe('[nova|tok|r1]');
        const plain = (await bashTool.execute!({ command: show, description: 'd', run_in_background: false }, opts)) as any;
        expect(plain.stdout.trim()).toBe('[||]');
    });

    it('in the background too', async () => {
        const bg = (await withBashCallEnv(env, () => bashTool.execute!({ command: show, description: 'd', run_in_background: true }, opts))) as any;
        const out = (await bashOutputTool.execute!({ bash_id: bg.bash_id, block: true, timeout: 10_000 }, opts)) as any;
        expect(JSON.stringify(out)).toContain('[nova|tok|r1]');
    });
});
