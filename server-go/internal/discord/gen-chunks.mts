// Generates testdata/chunks.json from electron/channels/discord-chunks.ts:
// node --experimental-strip-types server-go/internal/discord/gen-chunks.mts > server-go/internal/discord/testdata/chunks.json
import { splitDiscordMessage } from '../../../electron/channels/discord-chunks.ts';

let seed = 91;
const rnd = (n: number) => {
    seed = (seed * 1103515245 + 12345) & 0x7fffffff;
    return seed % n;
};
const atoms = ['word', ' ', '\n', '\n\n', '```js\n', '```\n', '~~~\n', '````py extra\n', '😀', '中文', '\t', ' ', 'x'.repeat(130), '  ```\n', '\r\n'];
const cases: { text: string; parts: string[] }[] = [];
for (const len of [5, 1999, 2000, 2001]) cases.push({ text: 'a'.repeat(len), parts: [] });
cases.push({ text: '😀'.repeat(1500), parts: [] });
cases.push({ text: '```ts\n' + 'const x = 1;\n'.repeat(400) + '```', parts: [] });
cases.push({ text: '```' + 'L'.repeat(150) + '\n' + 'y '.repeat(2000), parts: [] });
for (let i = 0; i < 24; i++) {
    let t = '';
    const target = 1800 + rnd(3000);
    while (t.length < target) t += atoms[rnd(atoms.length)];
    cases.push({ text: t, parts: [] });
}
for (const c of cases) c.parts = splitDiscordMessage(c.text);
process.stdout.write(JSON.stringify(cases));
