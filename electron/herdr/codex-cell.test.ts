import { describe, expect, it } from 'vitest';
import { codexCellOutput, parseCodexCell } from './codex-cell';

describe('parseCodexCell', () => {
    it('reads the commands a cell runs, with constants and templates over them', () => {
        const cell = parseCodexCell(
            [
                'const workdir="/repo", tmp=`/tmp/x`;',
                "const cmd=`cat '${tmp}/a.txt'`;",
                'await Promise.allSettled([',
                'tools.exec_command({cmd:"git status --short && echo \\"done\\"",workdir}),',
                "tools.exec_command({cmd,workdir,max_output_tokens:2000}),",
                'tools.exec_command({cmd:String.raw`grep -n "a\\b" x`,workdir}),',
                'tools.exec_command({ cmd: \'ls\', workdir }),',
                ']);',
            ].join('\n')
        );
        expect(cell.commands).toEqual([
            { command: 'git status --short && echo "done"' },
            { command: "cat '/tmp/x/a.txt'" },
            { command: 'grep -n "a\\b" x' },
            { command: 'ls' },
        ]);
        expect(cell.tools).toEqual(['exec_command', 'exec_command', 'exec_command', 'exec_command']);
        expect(cell.polls).toBe(false);
    });

    it('reads a request to leave the sandbox, and leaves a command it cannot know empty', () => {
        const cell = parseCodexCell(
            'const r=await Promise.allSettled([tools.exec_command({cmd:"git fetch origin main",workdir:wt,sandbox_permissions:"require_escalated",justification:"Fetch origin?",prefix_rule:["git","fetch"]}),' +
                '...cmds.map(c=>tools.exec_command({cmd:c,workdir:wt}))]);'
        );
        expect(cell.commands).toEqual([{ command: 'git fetch origin main', justification: 'Fetch origin?' }, { command: '' }]);
    });

    it('tells polls of running commands from cells that do something', () => {
        expect(parseCodexCell('text(await tools.write_stdin({session_id:1,chars:"",yield_time_ms:1000}));').polls).toBe(true);
        expect(parseCodexCell('[1,2].map(session_id=>tools.write_stdin({session_id,chars:""}))').polls).toBe(true);
        expect(parseCodexCell('tools.write_stdin({session_id:1,chars:"y\\n"})').polls).toBe(false);
        expect(parseCodexCell('text(await tools.image_gen__imagegen({prompt:"a cat"}))')).toEqual({ commands: [], tools: ['image_gen__imagegen'], polls: false });
        expect(parseCodexCell('text("hi")')).toEqual({ commands: [], tools: [], polls: false });
    });
});

describe('codexCellOutput', () => {
    it('takes off the header Codex puts on what a cell printed', () => {
        expect(codexCellOutput('Script completed\nWall time 1.1 seconds\nOutput:\nhello')).toEqual({ state: 'completed', text: 'hello' });
        expect(codexCellOutput('Script running with cell ID g2:10\nWall time 20.0 seconds\nOutput:\n')).toEqual({ state: 'running', cell: 'g2:10', text: '' });
        expect(codexCellOutput('Script failed\nWall time 0.0 seconds\nOutput:\nboom')).toEqual({ state: 'failed', text: 'boom' });
        expect(codexCellOutput('plain')).toEqual({ state: null, text: 'plain' });
    });
});
