import { describe, expect, it } from 'vitest';
import { memoryPlatformForId } from './memory-platform';

describe('memoryPlatformForId', () => {
    it('keeps the mapped platform', () => {
        expect(memoryPlatformForId('feishu', '123')).toBe('feishu');
    });
    it('files an unmapped Discord snowflake under discord', () => {
        expect(memoryPlatformForId(undefined, '1186262346839560192')).toBe('discord');
    });
    it('files a short unmapped id under telegram, as before', () => {
        expect(memoryPlatformForId(undefined, '123456789')).toBe('telegram');
    });
});
