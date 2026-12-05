import { HANDOFF_QUESTION_PATH } from '../shared/lib/handoffQuestions';
import { getPendingUserQuestions, respondToPendingUserQuestion } from './user-question';

/** E2E-only endpoint, never mounted on the unauthenticated Express server. */
export function handleHandoffQuestionRequest(path: string, method: string, body?: Buffer): Response | null {
    if (path !== HANDOFF_QUESTION_PATH) return null;
    if (method === 'GET') return Response.json(getPendingUserQuestions());
    if (method !== 'POST') return Response.json({ error: 'Method not allowed' }, { status: 405 });
    if (!body || body.byteLength > 65_536) return Response.json({ error: 'Invalid question response' }, { status: 400 });
    let data: unknown;
    try {
        data = JSON.parse(body.toString('utf8'));
    } catch {
        return Response.json({ error: 'Invalid JSON' }, { status: 400 });
    }
    if (!data || typeof data !== 'object' || Array.isArray(data)) return Response.json({ error: 'Invalid question response' }, { status: 400 });
    const { requestId, response } = data as Record<string, unknown>;
    if (typeof requestId !== 'string' || !response || typeof response !== 'object' || Array.isArray(response))
        return Response.json({ error: 'Invalid question response' }, { status: 400 });
    const { action, answers } = response as Record<string, unknown>;
    if (action !== 'accept' && action !== 'decline' && action !== 'cancel') return Response.json({ error: 'Invalid question action' }, { status: 400 });
    if (action === 'accept' && !Array.isArray(answers)) return Response.json({ error: 'Answers required' }, { status: 400 });
    // Do not normalize malformed network answers into a successful empty answer.
    if (
        answers !== undefined &&
        (!Array.isArray(answers) ||
            answers.some(
                answer =>
                    !answer ||
                    typeof answer !== 'object' ||
                    Array.isArray(answer) ||
                    !Array.isArray(answer.selected) ||
                    answer.selected.some((label: unknown) => typeof label !== 'string') ||
                    (answer.custom !== undefined && typeof answer.custom !== 'string')
            ))
    )
        return Response.json({ error: 'Invalid answers' }, { status: 400 });
    const ok = respondToPendingUserQuestion(requestId, { action, answers });
    return Response.json({ ok }, { status: ok ? 200 : 409 });
}
