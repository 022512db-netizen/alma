import type { UserQuestionDialogRequest, UserQuestionDialogResponse, UserQuestionDialogResolution } from '../../electron/user-question';
export const HANDOFF_QUESTION_PATH = '/api/handoff/user-questions';
export const HANDOFF_QUESTION_WS_PATH = '/ws/handoff/user-questions';
export type HandoffQuestionRequest = UserQuestionDialogRequest;
export type HandoffQuestionResponse = UserQuestionDialogResponse;
export type HandoffQuestionResolution = UserQuestionDialogResolution;
