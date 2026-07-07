/**
 * Round-trip test for the AskUserQuestion elicitation bridge.
 *
 * Verifies Alma's parser/response builder against the *real* agent encoder/decoder
 * shipped in `acp-extension-claude` — the authoritative wire contract. It:
 *   1. encodes sample questions the way the agent does (askUserQuestionsToCreateRequest)
 *   2. parses that request with Alma's parser
 *   3. simulates UI answers and builds the accept `content` with Alma's builder
 *   4. decodes the response the way the agent does (applyAskElicitationResponse)
 *   5. asserts the decoded answers match the simulated intent
 *
 * Run: npx tsx scripts/ask-user-question-roundtrip.test.ts
 */
// The agent's compiled encoder/decoder (installed via npx cold-start cache).
import {
    applyAskElicitationResponse,
    askUserQuestionsToCreateRequest,
    // eslint-disable-next-line import/no-unresolved
} from '/Users/me/.alma/npm-cache/_npx/ed9bb7337ca8ca9f/node_modules/acp-extension-claude/dist/elicitation.js';
import {
    buildElicitationResponseContent,
    buildPermissionOutcomeMeta,
    parseAskUserQuestionElicitation,
    parseAskUserQuestionPermissionMeta,
    type AskUserQuestionAnswer,
} from '../electron/acp-ask-user-question';

let failures = 0;
function assert(cond: boolean, label: string): void {
    if (cond) {
        console.log(`  ✓ ${label}`);
    } else {
        failures++;
        console.error(`  ✗ ${label}`);
    }
}

// The agent's AskUserQuestion tool input shape (questions[].{question,header,options,multiSelect}).
type AgentQuestion = {
    question: string;
    header: string;
    multiSelect?: boolean;
    options: { label: string; description?: string; preview?: string }[];
};

function roundTrip(name: string, agentQuestions: AgentQuestion[], simulate: (parsedCount: number) => AskUserQuestionAnswer[], expected: Record<string, string>): void {
    console.log(`\n▶ ${name}`);
    const toolInput = { questions: agentQuestions };

    // 1. Agent encodes questions → elicitation/create request.
    const request = askUserQuestionsToCreateRequest(agentQuestions, 'sess-1', 'tool-1');

    // 2. Alma parses it.
    const parsed = parseAskUserQuestionElicitation(request);
    assert(parsed !== null, 'parses to non-null');
    if (!parsed) return;
    assert(parsed.questions.length === agentQuestions.length, `question count = ${agentQuestions.length}`);

    // Sanity: parsed labels/descriptions survived the encode→parse trip.
    agentQuestions.forEach((q, i) => {
        const p = parsed.questions[i];
        assert(p.options.length === q.options.length, `q${i} option count`);
        assert(
            q.options.every((o, j) => p.options[j].label === o.label),
            `q${i} option labels preserved`
        );
        const wantDesc = q.options.find(o => o.description);
        if (wantDesc) {
            const gotDesc = p.options.find(o => o.label === wantDesc.label)?.description;
            assert(gotDesc === wantDesc.description, `q${i} option description preserved`);
        }
        assert(p.multiSelect === (q.multiSelect === true), `q${i} multiSelect flag`);
    });

    // 3. Simulate UI answers → Alma builds accept content.
    const answers = simulate(parsed.questions.length);
    const content = buildElicitationResponseContent(parsed, answers);

    // 4. Agent decodes the response back into tool answers.
    const decoded = applyAskElicitationResponse({ action: 'accept', content }, toolInput, agentQuestions);
    assert(decoded.action === 'answered', 'agent accepts the response');

    // 5. Decoded answers (keyed by question text) match intent.
    const decodedAnswers = (decoded.updatedInput?.answers ?? {}) as Record<string, string>;
    for (const [q, want] of Object.entries(expected)) {
        assert(decodedAnswers[q] === want, `answer for "${q}" = "${want}" (got "${decodedAnswers[q]}")`);
    }
    const extraKeys = Object.keys(decodedAnswers).filter(k => !(k in expected));
    assert(extraKeys.length === 0, `no unexpected answers (${extraKeys.join(', ') || 'none'})`);
}

// ---- Case 1: single question, pick an option (mirrors the screenshot) ----
roundTrip(
    'single-select, option chosen',
    [
        {
            question: '自动生成教程用哪个模型?',
            header: '模型',
            options: [
                { label: 'Claude API', description: 'Anthropic 官方 API' },
                { label: 'Workers AI', description: 'Cloudflare Workers AI' },
                { label: '两者结合' },
            ],
        },
    ],
    () => [{ selected: ['Workers AI'] }],
    { '自动生成教程用哪个模型?': 'Workers AI' }
);

// ---- Case 2: single question, custom free-text answer wins ----
roundTrip(
    'single-select, custom answer',
    [
        {
            question: 'Which database?',
            header: 'DB',
            options: [{ label: 'SQLite' }, { label: 'Postgres' }],
        },
    ],
    () => [{ selected: [], custom: 'DuckDB' }],
    { 'Which database?': 'DuckDB' }
);

// ---- Case 3: multiple questions, mixed multi-select + single ----
roundTrip(
    'multi-question, multi-select + single',
    [
        { question: 'Pick features', header: 'Features', multiSelect: true, options: [{ label: 'Auth' }, { label: 'Billing' }, { label: 'Search' }] },
        { question: 'Pick a theme', header: 'Theme', options: [{ label: 'Light' }, { label: 'Dark' }] },
    ],
    () => [{ selected: ['Auth', 'Search'] }, { selected: ['Dark'] }],
    { 'Pick features': 'Auth, Search', 'Pick a theme': 'Dark' }
);

// ---- Case 4: Codex requestUserInput permission-meta path ----
console.log('\n▶ codex requestUserInput permission-meta');
{
    const meta = {
        codex: {
            requestUserInput: {
                questions: [
                    { id: 'q1', header: 'Region', question: 'Which region?', options: [{ label: 'us-east' }, { label: 'eu-west' }], is_other: true },
                    { id: 'q2', header: 'Secret', question: 'API token?', is_secret: true },
                ],
            },
        },
    };
    const parsed = parseAskUserQuestionPermissionMeta(meta);
    assert(parsed !== null && parsed.source === 'codex', 'codex meta parses (source=codex)');
    if (parsed) {
        assert(parsed.questions.length === 2, 'codex: 2 questions');
        assert(parsed.questions[0].allowCustomAnswer === true, 'codex: is_other → allowCustomAnswer');
        assert(parsed.questions[1].isSecret === true, 'codex: is_secret → isSecret');
        assert(parsed.answerKeys[0] === 'q1' && parsed.answerKeys[1] === 'q2', 'codex: answerKeys use ids');
        const outcomeMeta = buildPermissionOutcomeMeta(parsed, [{ selected: ['eu-west'] }, { selected: [], custom: 'tok_123' }]);
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const answers = (outcomeMeta as any).codex.requestUserInput.answers;
        assert(JSON.stringify(answers.q1) === JSON.stringify({ answers: ['eu-west'] }), 'codex: q1 answer nested as {answers:[]}');
        assert(JSON.stringify(answers.q2) === JSON.stringify({ answers: ['tok_123'] }), 'codex: q2 custom answer nested');
    }
}

// ---- Case 5: old-Claude askUserQuestion permission-meta path ----
console.log('\n▶ old-claude askUserQuestion permission-meta');
{
    const meta = {
        claudeCode: {
            askUserQuestion: {
                allowCustomAnswer: true,
                questions: [{ header: 'Model', question: 'Which model?', multiSelect: false, options: [{ label: 'Opus' }, { label: 'Sonnet' }] }],
            },
        },
    };
    const parsed = parseAskUserQuestionPermissionMeta(meta);
    assert(parsed !== null && parsed.source === 'claude', 'old-claude meta parses (source=claude)');
    if (parsed) {
        assert(parsed.questions[0].allowCustomAnswer === true, 'old-claude: allowCustomAnswer propagated');
        const outcomeMeta = buildPermissionOutcomeMeta(parsed, [{ selected: ['Sonnet'] }]);
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const answers = (outcomeMeta as any).claudeCode.askUserQuestion.answers;
        assert(answers['Which model?'] === 'Sonnet', 'old-claude: answer keyed by question text');
    }
}

console.log(`\n${failures === 0 ? '✅ ALL PASSED' : `❌ ${failures} ASSERTION(S) FAILED`}`);
process.exit(failures === 0 ? 0 : 1);
