import { describe, expect, it } from 'vitest';
import { isHiddenDuplicateReply, isNearDuplicateReply } from './duplicateReply';

describe('isNearDuplicateReply', () => {
    it('catches a restatement of the same answer (real pair from the personal main chat)', () => {
        const a =
            '还没做。现在只有 Telegram、Discord 那种渠道消息能设置 reaction；personal 对话里的消息还没接入自动打 emoji 的逻辑；之前只做了用户手动点 emoji 反应。';
        const b =
            '我查了，确实还没做：现在只有 Telegram、Discord 那种渠道消息能设 reaction，personal 对话里还没接自动打 emoji 的逻辑，之前只做了手动点击的部分。';
        expect(isNearDuplicateReply(a, b)).toBe(true);
    });

    it('ignores punctuation, whitespace and markdown', () => {
        expect(isNearDuplicateReply('**改好了**，已经推到 main 了，0.4.450 在打包。', '改好了 已经推到main了 0.4.450在打包')).toBe(true);
    });

    it('a reply that moves the conversation on is not a repeat', () => {
        const a = '因为之前那个「修复」根本没修到跳转目标。现在那个 chat（w2:p21）还在写代码。等它提交，我直接合进 main 并发版，不再问你。';
        const b = '写代码的 agent 还在跑（w2:p21，working）。后端那个 notice 里确实没有 paneId，所以要加字段，Swift 那边也要改，这活儿不小。';
        expect(isNearDuplicateReply(a, b)).toBe(false);
        expect(
            isNearDuplicateReply('已经合进 main 了（#462），现在在等 main 的 CI。', '改好了，也发出去了：session chip 现在有 paneId 就跳 herdr chat。')
        ).toBe(false);
    });

    it('a repeat followed by a long new part is a real follow-up', () => {
        const a = '查完了，收件箱里有三件值得看一眼的事。';
        const b =
            a +
            '第一件是域名续费失败，账户美元余额不够，需要充值或者手动续费；第二件是 API 余额已经是负数了，不充值的话明天的定时任务会全部失败；第三件是服务器维护通知。';
        expect(isNearDuplicateReply(a, b)).toBe(false);
    });

    it('short replies never count ("好的" twice is fine)', () => {
        expect(isNearDuplicateReply('好的', '好的')).toBe(false);
        expect(isNearDuplicateReply('', 'anything at all here')).toBe(false);
    });
});

describe('isHiddenDuplicateReply', () => {
    it('is an assistant row the server marked', () => {
        expect(isHiddenDuplicateReply({ role: 'assistant' }, { personalDuplicateOf: 'm1' })).toBe(true);
        expect(isHiddenDuplicateReply({ role: 'assistant' }, {})).toBe(false);
        expect(isHiddenDuplicateReply({ role: 'user' }, { personalDuplicateOf: 'm1' })).toBe(false);
        expect(isHiddenDuplicateReply(null, { personalDuplicateOf: 'm1' })).toBe(false);
    });
});
