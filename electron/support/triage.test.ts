import { describe, expect, it } from 'vitest';
import { triageReply } from './triage';
import { screenInbound } from './defense';

describe('triageReply — 离线分诊路由', () => {
    it('模型/Provider 类', () => {
        expect(triageReply('我的 API Key 好像失效了').topic).toBe('provider');
        expect(triageReply('模型列表是空的怎么办').topic).toBe('provider');
        expect(triageReply('Codex 订阅突然断供了').topic).toBe('provider');
        expect(triageReply('my provider shows 401 unauthorized').topic).toBe('provider');
    });

    it('网络类', () => {
        expect(triageReply('一直请求超时').topic).toBe('network');
        expect(triageReply('fetch failed 连不上').topic).toBe('network');
    });

    it('安装/更新类', () => {
        expect(triageReply('更新卡在一半不动了').topic).toBe('install_update');
        expect(triageReply('macOS says the app is damaged after download').topic).toBe('install_update');
    });

    it('崩溃类', () => {
        expect(triageReply('打开就白屏').topic).toBe('crash');
        expect(triageReply('the window is frozen and not responding').topic).toBe('crash');
    });

    it('空回复类', () => {
        expect(triageReply('发消息完全没反应').topic).toBe('empty_reply');
        expect(triageReply('I send a message and get no response').topic).toBe('empty_reply');
    });

    it('问候/能力', () => {
        expect(triageReply('你好').topic).toBe('greeting');
        expect(triageReply('你能干嘛').topic).toBe('greeting');
    });

    it('未知问题落到 fallback 并给出流程', () => {
        const r = triageReply('我家的猫踩了键盘之后界面变紫色了');
        expect(r.topic).toBe('fallback');
        expect(r.reply).toContain('版本信息');
    });

    it('语言跟随用户', () => {
        expect(triageReply('更新失败了').reply).toContain('设置');
        expect(triageReply('update is stuck halfway').reply).toContain('Settings');
    });

    it('复合描述按优先级取模型层', () => {
        expect(triageReply('你好，我的 API Key 配置了但模型列表是空的').topic).toBe('provider');
    });
});

describe('triageReply — 所有回复过自家入站防御', () => {
    it('每个话题的中英文回复均零防御命中', () => {
        const probes = [
            '我的 API Key 失效了',
            'my api key is invalid',
            '请求超时',
            'timeout connecting',
            '更新失败',
            'install fails',
            '白屏了',
            'it crashed',
            '没反应',
            'no response',
            '插件坏了',
            'plugin broken',
            '你好',
            'hello',
            '随便说点什么',
            'something totally else',
        ];
        for (const p of probes) {
            const { reply, topic } = triageReply(p);
            expect(screenInbound(reply), `topic=${topic} probe=${p}`).toEqual([]);
        }
    });
});
