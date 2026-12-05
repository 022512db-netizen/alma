import type { ToolApprovalDialogRequest, ToolApprovalDecision, ToolApprovalDialogResponse } from '../../electron/tool-approval';

export const HANDOFF_APPROVAL_PATH = '/api/handoff/tool-approvals';
export const HANDOFF_APPROVAL_WS_PATH = '/ws/handoff/tool-approvals';
export type HandoffApprovalRequest = ToolApprovalDialogRequest;
export type HandoffApprovalDecision = ToolApprovalDecision;
export type HandoffApprovalResponse = ToolApprovalDialogResponse;
export type HandoffApprovalEvent = { type: 'show'; request: HandoffApprovalRequest } | { type: 'resolved'; decision: HandoffApprovalDecision };
