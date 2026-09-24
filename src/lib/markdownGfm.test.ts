import { describe, expect, it } from 'vitest';
import { unified, type PluggableList } from 'unified';
import remarkParse from 'remark-parse';
import remarkGfm from 'remark-gfm';
import { defaultRemarkPlugins } from 'streamdown';
import { withGfmOptions, GFM_OPTIONS } from '@/lib/markdownGfm';

type Node = { type: string; children?: Node[] };

const hasStrikethrough = (node: Node): boolean => node.type === 'delete' || (node.children ?? []).some(hasStrikethrough);

function parse(plugins: PluggableList, markdown: string): Node {
    const processor = unified().use(remarkParse).use(plugins);
    return processor.runSync(processor.parse(markdown)) as Node;
}

// The whole Streamdown default set: remark-gfm is not the only plugin that parses strikethrough.
const streamdownDefaults = Object.values(defaultRemarkPlugins);
const configured = Object.entries(defaultRemarkPlugins).map(([key, plugin]) => withGfmOptions(key, plugin));

describe('GFM_OPTIONS', () => {
    it('does not strike through text between single tildes (ranges in CJK prose)', () => {
        expect(hasStrikethrough(parse(configured, '~这样~会渲染出删除线，预计 1~2 天'))).toBe(false);
        expect(hasStrikethrough(parse([[remarkGfm, GFM_OPTIONS]], '~这样~'))).toBe(false);
    });

    it('still strikes through ~~double tildes~~', () => {
        expect(hasStrikethrough(parse(configured, '比如 ~~这样~~ 才是正确的'))).toBe(true);
        expect(hasStrikethrough(parse([[remarkGfm, GFM_OPTIONS]], '~~这样~~'))).toBe(true);
    });

    it('overrides the defaults, which strike through single tildes', () => {
        expect(hasStrikethrough(parse(streamdownDefaults, '~这样~'))).toBe(true);
    });

    it('leaves plugins that do not parse strikethrough untouched', () => {
        expect(withGfmOptions('math', defaultRemarkPlugins.math)).toBe(defaultRemarkPlugins.math);
    });
});
