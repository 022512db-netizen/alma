import { describe, expect, it } from 'vitest';
import { acpMappedModelIds, resolveAcpProxyModel } from './acp-proxy-model';

// The reported setup: Claude Code ACP linked to an OpenAI-compatible gateway, mapping
// default/opus -> group/claude-opus and haiku -> group/claude-haiku. Picking "haiku" in the
// picker makes Claude Code request group/claude-haiku; the proxy used to rewrite every
// request to the session target (group/claude-opus).
const mapping = { defaultModel: 'group/claude-opus', opusModel: 'group/claude-opus', haikuModel: 'group/claude-haiku' };
const target = 'group/claude-opus';

describe('acpMappedModelIds', () => {
    it('lists each explicitly mapped model once', () => {
        expect(acpMappedModelIds(mapping)).toEqual(['group/claude-opus', 'group/claude-haiku']);
    });

    it('is empty without a mapping', () => {
        expect(acpMappedModelIds(undefined)).toEqual([]);
        expect(acpMappedModelIds({ defaultModel: '  ' })).toEqual([]);
    });
});

describe('resolveAcpProxyModel', () => {
    const known = acpMappedModelIds(mapping);

    it('keeps the mapped haiku model Claude Code requests after a switch to haiku', () => {
        expect(resolveAcpProxyModel('group/claude-haiku', target, known)).toBe('group/claude-haiku');
    });

    it('keeps the default slot model', () => {
        expect(resolveAcpProxyModel('group/claude-opus', target, known)).toBe('group/claude-opus');
    });

    it('drops a context-window suffix when only the base model is known', () => {
        expect(resolveAcpProxyModel('group/claude-opus[1m]', target, known)).toBe('group/claude-opus');
    });

    it('passes through a model the linked provider lists, even when unmapped', () => {
        expect(resolveAcpProxyModel('group/claude-sonnet', target, [...known, 'group/claude-sonnet'])).toBe('group/claude-sonnet');
    });

    it('still forces the session target for an id the provider cannot serve', () => {
        expect(resolveAcpProxyModel('claude-sonnet-4-5-20250929', target, known)).toBe(target);
        // Unmapped slots fall back to Alma's selected alias in the launch env; not passed through.
        expect(resolveAcpProxyModel('haiku', target, known)).toBe(target);
    });

    it('without a session target, leaves the request model alone', () => {
        expect(resolveAcpProxyModel('claude-x', undefined, known)).toBe('claude-x');
        expect(resolveAcpProxyModel(undefined, undefined, known)).toBeUndefined();
        expect(resolveAcpProxyModel(undefined, target, known)).toBe(target);
    });
});
