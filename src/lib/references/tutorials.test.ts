import { describe, it, expect } from 'vitest';
import { kindTutorial, isFunctionalKind } from './tutorials';

const FUNCTIONAL = ['skill', 'agent', 'tool', 'mcp', 'model', 'prompt', 'cron', 'plan', 'module', 'host', 'provider', 'memory', 'mission', 'task'] as const;
const CONTENT = ['thread', 'message', 'snippet', 'file', 'artifact'] as const;

// Every question the tutorial promised to answer, as the reader would look for it.
const SECTIONS = [
    '## What it is',
    '## When to reach for it',
    '## Before you use it',
    '## How to ask for it',
    '## What it can touch',
    '## What will ask first',
    '## Where it stops',
    '## Examples',
    '## Backing out',
];

describe('kind tutorials', () => {
    it.each(FUNCTIONAL)('%s answers every section a user needs before using it', kind => {
        const text = kindTutorial(kind);
        expect(text, `${kind} has no tutorial`).toBeTruthy();
        for (const section of SECTIONS) expect(text, `${kind} is missing "${section}"`).toContain(section);
    });

    it.each(CONTENT)('%s has no tutorial — content objects show their content instead', kind => {
        expect(kindTutorial(kind)).toBeNull();
        expect(isFunctionalKind(kind)).toBe(false);
    });

    it('needs nothing at runtime: tutorials are static strings, readable with no model connected', () => {
        for (const kind of FUNCTIONAL) expect(typeof kindTutorial(kind)).toBe('string');
    });
});
