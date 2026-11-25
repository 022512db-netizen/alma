import { type ReactNode, type Ref, type FormEvent, type MutableRefObject, memo, useMemo, useState, useCallback, useRef, useEffect } from 'react';
import { toast } from 'sonner';
import {
    PromptInput,
    PromptInputAttachments,
    PromptInputFileUpload,
    PromptInputSubmit,
    PromptInputTextarea,
    type PromptInputTextareaRef,
    PromptInputToolbar,
    PromptInputTools,
    SafePromptInputModelCombobox,
    type SkillToken,
} from '@/components/ai-elements/prompt-input';
import { GoalLoopComposerAction } from '@/components/GoalLoopComposerAction';
import { GoalLoopIndicator } from '@/components/GoalLoopIndicator';
import { SpeechInputAction } from '@/components/SpeechInputAction';
import { WorkspaceSelectorAction } from '@/components/WorkspaceSelectorAction';
import { CapabilitiesAction } from '@/components/CapabilitiesAction';
import { AUTO_SKILL_SELECTION, type SkillSelectionMode } from '@/components/SkillSelectorAction';
import { ReasoningEffortAction, type ReasoningEffort } from '@/components/ReasoningEffortAction';
import { ImageAspectAction } from '@/components/ImageAspectAction';
import { IncognitoAction } from '@/components/IncognitoAction';
import { mentionArmedAtom } from '@/atoms/references';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import type { AttachmentDraft } from '@/lib/attachmentUtils';
import type { ExtendedToolSelectionMode } from '@/constants/tools';
import { buildModelOptions } from '@/lib/modelUtils';
import type { ModelWithProvider } from '@/services';
import { useI18n, useSettings, usePrompts, useSkills, usePluginCommands } from '@/hooks';
import { PromptsPicker, type BuiltInCommand, type PickerSelectResult } from '@/components/PromptsPicker';
import type { ACPAvailableCommand } from '@/types/acp';
import { cn } from '@/lib/utils';
import { ComposerReplyBar } from '@/components/chat/MessageReply';
import type { ChatMessageReplyTo } from '@/types/chat';
import { useAtom, useSetAtom } from 'jotai';
import { pendingComposerSendAtom, pendingReferenceInsertAtom } from '@/atoms/references';
import { ReferencePicker } from '@/components/references/ReferencePicker';
import { SCRATCH_REFERENCE_LIMIT, allocateTokenLabel, tokensInDraft, type ComposerReferenceToken, type ReferenceCandidate } from '@/lib/references/core';
import { findReferenceTriggerRun, insertReferenceShorthand } from '@/lib/references/composer';
import { findSlashTrigger, openSlashTrigger } from '@/lib/composerSlash';

const DEFAULT_ACCEPT =
    'image/*,.pdf,.doc,.docx,.txt,.md,.json,.csv,.tex,.bib,.log,.xml,.yaml,.yml,.toml,.ini,.html,.css,.js,.jsx,.ts,.tsx,.py,.rb,.go,.rs,.java,.c,.cc,.cpp,.h,.hpp,.sh,.zsh,.sql,.ipynb,.rtf';
const DEFAULT_MAX_SIZE_MB = 10;

function escapeRegExp(value: string): string {
    return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

const NO_SKILL_TOKENS: SkillToken[] = [];

/**
 * Configuration for the built-in slash-command picker. When provided, the
 * composer owns the whole "/" mechanic: trigger detection, the candidate
 * popup (prompts / skills / plugin commands / optional ACP & built-in
 * commands), plugin command execution, trigger-text cleanup, and skill
 * selection (a visible <skill> token toggled in the input + the composer's
 * skill selection kept in sync via onSkillsChange). Pages only supply
 * onSubmitContent — how to submit content immediately (prompt chosen, or a
 * parameterless command).
 */
export interface SlashPickerConfig {
    acpCommands?: ACPAvailableCommand[];
    builtInCommands?: BuiltInCommand[];
    onSubmitContent: (content: string) => void;
}

/**
 * Configuration for the `@` reference picker. When provided, the composer owns
 * the whole mechanic: caret-aware trigger detection, the grouped candidate
 * popup (files, projects, hosts, agents, skills, prompts, threads, messages,
 * snippets, …), trigger-text replacement with a `@label` badge, the token
 * table kept in sync via onReferenceTokensChange, and consumption of
 * "reference this" requests from elsewhere in the UI (pendingReferenceInsertAtom).
 * Pages materialise `@label` → `@[label](alma://…)` at submit time.
 */
export interface ReferencePickerConfig {
    threadId?: string | null;
    workspaceId?: string | null;
}

const NO_REFERENCE_TOKENS: ComposerReferenceToken[] = [];

export interface ChatComposerProps {
    // Form state
    input: string;
    onInputChange: (value: string) => void;
    referenceTokens?: ComposerReferenceToken[];
    onReferenceTokensChange?: (tokens: ComposerReferenceToken[]) => void;
    attachments: AttachmentDraft[];
    onFileSelect: (file: File, dataUrl?: string, mediaType?: string, filePath?: string) => void;
    onImagePaste?: (file: File, dataUrl: string) => void;
    onRemoveAttachment: (index: number) => void;

    // Toolbar state
    selectedModel: string;
    onModelChange: (value: string) => void;
    selectedTools: ExtendedToolSelectionMode;
    onToolsChange: (tools: ExtendedToolSelectionMode) => void;
    selectedMCPServers: string[];
    onMCPServersChange: (servers: string[]) => void;
    toolsCompactView: boolean;
    onToolsCompactViewChange: (compact: boolean) => void;
    selectedSkillIds: SkillSelectionMode;
    onSkillsChange: (skills: SkillSelectionMode) => void;
    reasoningEffort: ReasoningEffort;
    /** `auto` marks a clamp to the model's supported levels, not a user choice. */
    onReasoningEffortChange: (effort: ReasoningEffort, options?: { auto?: boolean }) => void;
    /** Fast (priority tier) choice for this chat; null = the provider's default. */
    fastMode?: boolean | null;
    onFastModeChange?: (fast: boolean) => void;
    workspaceId?: string | null;
    onWorkspaceChange: (id: string | null) => void;
    enableArtifacts: boolean;
    onArtifactsChange: (enabled: boolean) => void;
    useWorktree?: boolean | null;
    onUseWorktreeChange?: (enabled: boolean) => void;
    isIncognito: boolean;
    onIncognitoChange: (incog: boolean) => void;

    // Capability + display
    models: ModelWithProvider[] | null | undefined;
    threadHasMessages?: boolean;

    // Submit
    onSubmit: () => void;
    isSubmitting?: boolean;
    isStreaming?: boolean;
    onStop?: () => void;
    errorMode?: boolean;

    // Behavior knobs
    acceptedFileTypes?: string;
    maxSizeInMB?: number;
    textareaPlaceholder?: string;
    textareaMinHeight?: number;
    textareaMaxHeight?: number;
    textareaResizable?: boolean;
    textareaAutoFocus?: boolean;
    textareaRef?: Ref<PromptInputTextareaRef>;
    onTextareaHeightChange?: (h: number) => void;

    // Built-in slash-command picker (see SlashPickerConfig)
    slashPicker?: SlashPickerConfig;
    // Built-in `@` reference picker (see ReferencePickerConfig)
    referencePicker?: ReferencePickerConfig;

    // Slots — consumers extend the toolbar without re-implementing it
    toolsExtras?: ReactNode;
    rightExtras?: ReactNode;
    overlay?: ReactNode;
    children?: ReactNode; // rendered inside the form after the toolbar (extra pickers, etc.)

    /**
     * The pane around this composer has a dragged reference over it
     * (useReferenceDropZone): the frame answers in the primary colour so the
     * drop's destination is visible wherever the pointer is.
     */
    referenceDropActive?: boolean;

    // Class hooks
    className?: string;
    formClassName?: string;
    /** Message being replied to: shown above the input; Esc or ✕ cancels it. */
    replyTo?: ChatMessageReplyTo | null;
    onCancelReply?: () => void;
}

/**
 * The single source of truth for the chat composer UI. Both the new-chat
 * hero (src/pages/Main.tsx) and the active-thread page (src/pages/Chat.tsx)
 * render this. State stays controlled in the parent so persistence / side
 * effects / slash-command logic remain page-specific.
 *
 * Slots:
 *   • overlay      — absolute element behind/over the form (e.g. Christmas snow)
 *   • toolsExtras  — appended to the left toolbar after the model combobox
 *   • rightExtras  — prepended to the right action group (before Incognito)
 *   • children     — rendered inside the form below the toolbar (slash pickers)
 */
// Canonical low→high ordering of reasoning efforts, used to sort a model's
// supported levels and to clamp an out-of-range selection to the nearest level
// the model actually allows.
const EFFORT_ORDER: ReasoningEffort[] = ['low', 'medium', 'high', 'xhigh', 'max', 'ultra'];

// Standard efforts assumed for models that don't declare their supported levels.
const DEFAULT_REASONING_EFFORTS: ReasoningEffort[] = ['low', 'medium', 'high', 'xhigh'];

function ChatComposerInner({
    input,
    onInputChange,
    attachments,
    onFileSelect,
    onImagePaste,
    onRemoveAttachment,

    selectedModel,
    onModelChange,
    selectedTools,
    onToolsChange,
    selectedMCPServers,
    onMCPServersChange,
    toolsCompactView,
    onToolsCompactViewChange,
    selectedSkillIds,
    onSkillsChange,
    reasoningEffort,
    onReasoningEffortChange,
    fastMode,
    onFastModeChange,
    workspaceId,
    onWorkspaceChange,
    enableArtifacts,
    onArtifactsChange,
    useWorktree,
    onUseWorktreeChange,
    isIncognito,
    onIncognitoChange,

    models,
    threadHasMessages = false,

    onSubmit,
    isSubmitting = false,
    isStreaming = false,
    onStop,
    errorMode = false,

    acceptedFileTypes = DEFAULT_ACCEPT,
    maxSizeInMB = DEFAULT_MAX_SIZE_MB,
    textareaPlaceholder,
    textareaMinHeight = 64,
    textareaMaxHeight = 280,
    textareaResizable = true,
    textareaAutoFocus = false,
    textareaRef,
    onTextareaHeightChange,

    slashPicker,
    referencePicker,
    referenceTokens = NO_REFERENCE_TOKENS,
    onReferenceTokensChange,

    toolsExtras,
    rightExtras,
    overlay,
    children,

    referenceDropActive = false,
    className,
    formClassName,
    replyTo,
    onCancelReply,
}: ChatComposerProps) {
    const { t } = useI18n();
    const { settings, updateSettings } = useSettings();

    // ── Slash-command picker (owned by the composer; see SlashPickerConfig) ──
    const [slashPickerOpen, setSlashPickerOpen] = useState(false);
    const [slashSearchValue, setSlashSearchValue] = useState('');
    // The "/" whose picker the reader closed (Esc, a click outside): it stays
    // closed until that "/" is gone (see openSlashTrigger).
    const slashClosedAtRef = useRef<number | null>(null);
    const [refPickerOpen, setRefPickerOpen] = useState(false);
    // A bare `@` opens the rail's `@` page so it is already there to receive the
    // first attachment. It stays empty until one arrives: the picker is for
    // finding, the page is for what was found AND kept.
    const setMentionArmed = useSetAtom(mentionArmedAtom);
    useEffect(() => {
        if (refPickerOpen) setMentionArmed(true);
    }, [refPickerOpen, setMentionArmed]);
    const [refSearchValue, setRefSearchValue] = useState('');
    const [pendingReferenceInsert, setPendingReferenceInsert] = useAtom(pendingReferenceInsertAtom);
    const consumedReferenceInsertRef = useRef<number | null>(null);
    const [pendingComposerSend, setPendingComposerSend] = useAtom(pendingComposerSendAtom);
    const consumedComposerSendRef = useRef<number | null>(null);
    // Latest values for callbacks that must stay referentially stable.
    const inputRef = useRef(input);
    inputRef.current = input;
    const referenceTokensRef = useRef(referenceTokens);
    referenceTokensRef.current = referenceTokens;
    const { prompts } = usePrompts();
    const { enabledSkills } = useSkills();
    const { commands: pluginCommands, executeCommand: executePluginCommand } = usePluginCommands();

    // Internal handle on the textarea (merged with the caller's textareaRef)
    // so skill selection can restore focus/caret without page involvement.
    const internalTextareaRef = useRef<PromptInputTextareaRef | null>(null);
    const setTextareaRef = useCallback(
        (node: PromptInputTextareaRef | null) => {
            internalTextareaRef.current = node;
            if (typeof textareaRef === 'function') {
                textareaRef(node);
            } else if (textareaRef) {
                (textareaRef as MutableRefObject<PromptInputTextareaRef | null>).current = node;
            }
        },
        [textareaRef]
    );

    const enabledSkillsByName = useMemo(() => {
        const map = new Map<string, SkillToken>();
        for (const skill of enabledSkills) {
            map.set(skill.name, { id: skill.id, name: skill.name });
        }
        return map;
    }, [enabledSkills]);

    // Skill tokens rendered as inline badges in the textarea, derived from
    // the controlled input value — so tokens arriving via any path (slash
    // picker, restored drafts, deep-link prefill) badge up automatically.
    const slashSelectedSkills = useMemo<SkillToken[]>(() => {
        if (!input.includes('<')) return NO_SKILL_TOKENS;
        const tokens: SkillToken[] = [];
        const seenNames = new Set<string>();
        for (const match of input.matchAll(/<([^>\n]+)>/g)) {
            const name = match[1].trim();
            if (!name || seenNames.has(name)) continue;
            const skill = enabledSkillsByName.get(name);
            if (!skill) continue;
            tokens.push(skill);
            seenNames.add(name);
        }
        return tokens.length > 0 ? tokens : NO_SKILL_TOKENS;
    }, [input, enabledSkillsByName]);

    const handleInputChange = useCallback(
        (value: string) => {
            onInputChange(value);
            if (referencePicker) {
                // Caret-aware: the `@` run must end at the caret (not just at the
                // end of the value) so editing mid-text does not pop the picker.
                const caret = internalTextareaRef.current?.selectionStart ?? value.length;
                const before = value.slice(0, caret);
                // One canonical run rule (findReferenceTriggerRun). While the
                // picker is open the query may contain single spaces so
                // multi-word object names ("Claude Code …") stay searchable;
                // a double space, newline or Escape ends the session.
                const run = findReferenceTriggerRun(before, { allowSpaces: refPickerOpen });
                if (run) {
                    setRefSearchValue(run.query);
                    setRefPickerOpen(true);
                } else if (refPickerOpen) {
                    setRefPickerOpen(false);
                    setRefSearchValue('');
                }
            }
            if (!slashPicker) return;
            // Trigger when "/" is at start or after whitespace and any candidates exist
            const { trigger, closedAt } = openSlashTrigger(value, slashClosedAtRef.current);
            slashClosedAtRef.current = closedAt;
            const hasCandidates =
                prompts.length > 0 ||
                pluginCommands.length > 0 ||
                enabledSkills.length > 0 ||
                (slashPicker.acpCommands?.length ?? 0) > 0 ||
                (slashPicker.builtInCommands?.length ?? 0) > 0;
            if (trigger && hasCandidates) {
                setSlashSearchValue(trigger.query);
                setSlashPickerOpen(true);
            } else {
                setSlashPickerOpen(false);
                setSlashSearchValue('');
            }
        },
        [onInputChange, slashPicker, referencePicker, refPickerOpen, prompts.length, pluginCommands.length, enabledSkills.length]
    );

    /**
     * Insert references as `@label` badges at the caret (the first replacing an
     * active `@query` trigger run) and register their tokens. Several at once
     * are laid down in ONE pass: refs are assigned on render, so two sequential
     * single inserts would both read the pre-insert draft and the second would
     * overwrite the first. Returns the labels actually inserted (a scratch
     * reference over the per-question cap is skipped with a toast).
     */
    const insertReferenceTokens = useCallback(
        (
            candidates: ReadonlyArray<{ uri: string; kind: ComposerReferenceToken['kind']; title: string }>,
            options?: { replaceTrigger?: boolean; focus?: boolean }
        ): string[] => {
            if (candidates.length === 0) return [];
            let tokens = referenceTokensRef.current;
            const textarea = internalTextareaRef.current;
            let text = inputRef.current;
            let caret = textarea && document.activeElement === textarea ? textarea.selectionStart : text.length;
            // Temporary references are capped per question (Been's rule: at
            // most five on the table per turn) — counted on the draft text, so
            // a deleted @ frees its slot.
            let scratchInDraft = tokensInDraft(text, tokens).filter(t => t.kind === 'scratch').length;
            const labels: string[] = [];
            let overLimit = false;
            candidates.forEach((candidate, index) => {
                const known = tokens.some(t => t.uri === candidate.uri);
                if (candidate.kind === 'scratch' && !known) {
                    if (scratchInDraft >= SCRATCH_REFERENCE_LIMIT) {
                        overLimit = true;
                        return;
                    }
                    scratchInDraft += 1;
                }
                const label = allocateTokenLabel(candidate.title, candidate.uri, tokens);
                if (!known) tokens = [...tokens, { label, uri: candidate.uri, kind: candidate.kind }];
                // Only the first insertion may swallow the `@query` the user typed.
                const step = insertReferenceShorthand(text, caret, label, index === 0 ? options : { replaceTrigger: false });
                text = step.text;
                caret = step.caret;
                labels.push(label);
            });
            if (overLimit) toast.error(t('references.scratch.limit'));
            if (labels.length === 0) return labels;
            const nextCaret = caret;
            onReferenceTokensChange?.(tokens);
            onInputChange(text);
            setRefPickerOpen(false);
            setRefSearchValue('');
            // `focus: false` when the request comes from a surface that stays
            // open (the 参考 tray): focusing the composer would count as
            // focus-outside for a modal dialog and dismiss it under the user.
            if (options?.focus !== false) {
                setTimeout(() => {
                    const node = internalTextareaRef.current;
                    if (!node) return;
                    node.focus();
                    node.setSelectionRange(nextCaret, nextCaret);
                }, 0);
            }
            return labels;
        },
        [onInputChange, onReferenceTokensChange, t]
    );

    const insertReferenceToken = useCallback(
        (candidate: { uri: string; kind: ComposerReferenceToken['kind']; title: string }, options?: { replaceTrigger?: boolean }): string | null =>
            insertReferenceTokens([candidate], options)[0] ?? null,
        [insertReferenceTokens]
    );

    const handleReferenceSelect = useCallback(
        (candidate: ReferenceCandidate) => {
            insertReferenceToken({ uri: candidate.uri, kind: candidate.kind, title: candidate.title }, { replaceTrigger: true });
        },
        [insertReferenceToken]
    );

    // Kind autocomplete: rewrite the active `@<query>` run to `@<prefix>:` so
    // Leaving a kind drill-down: the inverse of handleReferenceKindPick —
    // strip the `kind:` that follows the trigger, keeping the picker open on
    // the mixed list. The caret lands where the prefix was, so typing carries
    // straight on.
    const handleReferenceKindClear = useCallback(() => {
        const textarea = internalTextareaRef.current;
        const current = inputRef.current;
        const caret = textarea && document.activeElement === textarea ? textarea.selectionStart : current.length;
        const before = current.slice(0, caret);
        const run = findReferenceTriggerRun(before, { allowSpaces: true });
        if (!run) {
            setRefSearchValue('');
            return;
        }
        // run.start points at '@'; drop everything from there up to the caret
        // except the '@' itself.
        const next = `${current.slice(0, run.start)}@${current.slice(caret)}`;
        const nextCaret = run.start + 1;
        onInputChange(next);
        setRefSearchValue('');
        setRefPickerOpen(true);
        setTimeout(() => {
            const node = internalTextareaRef.current;
            if (!node) return;
            node.focus();
            node.setSelectionRange(nextCaret, nextCaret);
        }, 0);
    }, [onInputChange]);

    // the picker narrows to that kind. Keeps the picker open (it re-reads the
    // new search value), no token inserted.
    const handleReferenceKindPick = useCallback(
        (prefix: string) => {
            const textarea = internalTextareaRef.current;
            const current = inputRef.current;
            const caret = textarea && document.activeElement === textarea ? textarea.selectionStart : current.length;
            const before = current.slice(0, caret);
            const run = findReferenceTriggerRun(before, { allowSpaces: true });
            const runStart = run ? run.start : caret;
            const next = `${current.slice(0, runStart)}@${prefix}:${current.slice(caret)}`;
            const nextCaret = runStart + prefix.length + 2; // '@' + prefix + ':'
            onInputChange(next);
            setRefSearchValue(`${prefix}:`);
            setRefPickerOpen(true);
            setTimeout(() => {
                const node = internalTextareaRef.current;
                if (!node) return;
                node.focus();
                node.setSelectionRange(nextCaret, nextCaret);
            }, 0);
        },
        [onInputChange]
    );

    // "Reference this" requests from the message action bar / selection popover /
    // artifact file tree land here. Only the composer that has a picker config
    // (i.e. the active page's composer) consumes them.
    useEffect(() => {
        if (!referencePicker || !pendingReferenceInsert) return;
        if (consumedReferenceInsertRef.current === pendingReferenceInsert.nonce) return;
        consumedReferenceInsertRef.current = pendingReferenceInsert.nonce;
        setPendingReferenceInsert(null);
        const { token, extraTokens, submitPrompt, keepFocus } = pendingReferenceInsert;
        const draft = inputRef.current;
        const [label] = insertReferenceTokens(
            [token, ...(extraTokens ?? [])].map(item => ({ uri: item.uri, kind: item.kind, title: item.label })),
            { replaceTrigger: false, focus: !keepFocus }
        );
        if (!submitPrompt || !label) return;
        // A custom selection action sends at once — but only over an empty
        // draft; half-typed text is the user's, so then the line lands under
        // it in the composer for them to send.
        const line = `${submitPrompt} @${label} `;
        if (!draft.trim() && slashPicker?.onSubmitContent) slashPicker.onSubmitContent(line);
        else onInputChange(`${draft.trimEnd()}${draft.trim() ? '\n' : ''}${line}`);
    }, [pendingReferenceInsert, referencePicker, insertReferenceTokens, setPendingReferenceInsert, slashPicker, onInputChange]);

    // A selection quick action hands over a whole message. Same rule as
    // above: an empty draft sends it at once, a half-typed one gets it
    // appended and the user presses Enter.
    useEffect(() => {
        if (!referencePicker || !pendingComposerSend) return;
        if (consumedComposerSendRef.current === pendingComposerSend.nonce) return;
        consumedComposerSendRef.current = pendingComposerSend.nonce;
        setPendingComposerSend(null);
        const draft = inputRef.current;
        const text = pendingComposerSend.text;
        if (!draft.trim() && slashPicker?.onSubmitContent) slashPicker.onSubmitContent(text);
        else onInputChange(`${draft.trimEnd()}${draft.trim() ? '\n' : ''}${text}`);
    }, [pendingComposerSend, referencePicker, setPendingComposerSend, slashPicker, onInputChange]);

    // The draft can change without a keystroke (sent, cleared, restored by the
    // page): a picker whose "/" is gone closes with it. Sending "/foo" that
    // matched nothing used to leave the list over an empty field.
    useEffect(() => {
        if (findSlashTrigger(input)) return;
        slashClosedAtRef.current = null;
        setSlashPickerOpen(false);
        setSlashSearchValue('');
    }, [input]);

    // Closed without a pick: remember which "/" so typing on doesn't reopen it.
    const handleSlashOpenChange = useCallback(
        (open: boolean) => {
            if (!open) slashClosedAtRef.current = findSlashTrigger(input)?.start ?? null;
            setSlashPickerOpen(open);
        },
        [input]
    );

    const handleSlashSelect = useCallback(
        (result: PickerSelectResult) => {
            if (!slashPicker) return;
            // Remove the "/" trigger text
            const baseInput = input.replace(/(?:^|\s)\/\S*$/, '').trim();
            setSlashPickerOpen(false);
            setSlashSearchValue('');

            if (result.type === 'prompt') {
                // Prompts submit immediately with their content
                const content = result.prompt.content;
                slashPicker.onSubmitContent(baseInput ? `${baseInput} ${content}` : content);
            } else if (result.type === 'plugin-command') {
                const command = result.command;
                onInputChange(baseInput);
                const commandName = command.title || command.id;
                executePluginCommand(command.id).catch(err => {
                    toast.error(`${commandName} failed: ${err?.message || 'Unknown error'}`);
                });
            } else if (result.type === 'built-in-command') {
                const commandText = `/${result.command.id}`;
                slashPicker.onSubmitContent(baseInput ? `${baseInput} ${commandText}` : commandText);
            } else if (result.type === 'acp-command') {
                const command = result.command;
                const commandText = `/${command.name}`;
                // Commands that expect input get a trailing space for the user to
                // type into; parameterless ones submit immediately
                if (command.input?.hint) {
                    onInputChange(baseInput ? `${baseInput} ${commandText} ` : `${commandText} `);
                } else {
                    slashPicker.onSubmitContent(baseInput ? `${baseInput} ${commandText}` : commandText);
                }
            } else if (result.type === 'skill') {
                // Toggle a visible <skill> token in the input and keep the
                // composer's skill selection in sync (same behavior on the
                // new-chat hero and the thread page).
                const skill = result.skill;
                const skillTokenText = `<${skill.name}>`;
                const skillTokenWithBoundary = new RegExp(`(?:^|\\s)${escapeRegExp(skillTokenText)}(?=\\s|$)`);
                const enabled = !skillTokenWithBoundary.test(baseInput);

                if (selectedSkillIds === AUTO_SKILL_SELECTION || selectedSkillIds == null) {
                    // Switch from auto mode to manual with just this skill
                    onSkillsChange(enabled ? [skill.id] : []);
                } else {
                    const ids = selectedSkillIds;
                    if (enabled) {
                        onSkillsChange(ids.includes(skill.id) ? ids : [...ids, skill.id]);
                    } else {
                        onSkillsChange(ids.filter(id => id !== skill.id));
                    }
                }

                let finalContent: string;
                if (enabled) {
                    finalContent = baseInput ? `${baseInput} ${skillTokenText} ` : `${skillTokenText} `;
                } else {
                    const skillTokenGlobalWithBoundary = new RegExp(`(?:^|\\s)${escapeRegExp(skillTokenText)}(?=\\s|$)`, 'g');
                    finalContent = baseInput
                        .replace(skillTokenGlobalWithBoundary, ' ')
                        .replace(/\s{2,}/g, ' ')
                        .trim();
                }
                onInputChange(finalContent);

                // Focus textarea and move cursor to end
                setTimeout(() => {
                    const node = internalTextareaRef.current;
                    if (node) {
                        node.focus();
                        node.setSelectionRange(finalContent.length, finalContent.length);
                    }
                }, 0);
            }
        },
        [slashPicker, input, onInputChange, executePluginCommand, selectedSkillIds, onSkillsChange]
    );

    const selectedModelMeta = useMemo(() => {
        if (!selectedModel || !models) return null;
        return models.find(m => `${m.providerId}:${m.id}` === selectedModel) ?? null;
    }, [selectedModel, models]);

    const supportsTools = selectedModelMeta?.capabilities?.functionCalling === true || selectedModelMeta?.capabilities?.functionCallingViaXml === true;
    // An ACP model gets the picker only once its agent advertised a thinking-depth
    // option (Claude Code "effort", codex-acp "reasoning_effort"): the server then
    // applies the level through session/set_config_option. Other agents ignore ours.
    const supportsReasoning =
        selectedModelMeta?.capabilities?.reasoning === true &&
        (selectedModelMeta.providerType !== 'acp' || (selectedModelMeta.capabilities.acpEffortLevels?.length ?? 0) > 0);
    // The aspect-ratio control only makes sense when an image-GENERATION model is selected.
    const supportsImageOutput = selectedModelMeta?.capabilities?.imageOutput === true;

    // Per-model thinking levels (e.g. gpt-5.6-* expose max/ultra). Falls back to
    // the standard set when the model doesn't declare its supported levels.
    const availableEfforts = useMemo<ReasoningEffort[] | undefined>(() => {
        const raw = (selectedModelMeta?.capabilities as { reasoningLevels?: unknown } | undefined)?.reasoningLevels;
        if (!Array.isArray(raw) || raw.length === 0) return undefined;
        const set = new Set(raw as string[]);
        const filtered = EFFORT_ORDER.filter(e => set.has(e));
        return filtered.length ? filtered : undefined;
    }, [selectedModelMeta]);

    // Clamp the selected effort to what the model supports so we never send an
    // unsupported level to the backend: the nearest level at or above the one
    // chosen (medium → high on a low/high/max model), else the model's top
    // (ultra → xhigh when switching to a model that maxes out lower). Snapping
    // straight to the top turned a default `medium` into `max` on DeepSeek.
    // Flagged `auto` so the parent does not treat it as the user's pick: the
    // thread's persisted level may not have been applied yet, and a clamp
    // that claimed the ref used to lock it out and overwrite it in the DB.
    useEffect(() => {
        if (!supportsReasoning || reasoningEffort === 'off') return;
        const allowed = availableEfforts ?? DEFAULT_REASONING_EFFORTS;
        if (!allowed.includes(reasoningEffort)) {
            const from = EFFORT_ORDER.indexOf(reasoningEffort);
            const nearest =
                EFFORT_ORDER.slice(from + 1).find(e => allowed.includes(e)) ?? [...EFFORT_ORDER].reverse().find(e => allowed.includes(e)) ?? 'medium';
            onReasoningEffortChange(nearest, { auto: true });
        }
    }, [supportsReasoning, reasoningEffort, availableEfforts, onReasoningEffortChange]);

    // Fast shows only for models that offer the priority tier (or an ACP agent's Fast switch); with no choice
    // on the chat it reflects what the provider will do by default.
    const supportsFast = selectedModelMeta?.capabilities?.serviceTiers?.includes('priority') === true || selectedModelMeta?.capabilities?.acpFastMode === true;
    const effectiveFast = fastMode ?? selectedModelMeta?.capabilities?.defaultServiceTier === 'priority';

    const modelOptions = useMemo(() => buildModelOptions(models), [models]);

    const placeholder = textareaPlaceholder ?? t('chat.typing');

    // Submitting stays possible while streaming — it parks the message in the
    // queue, which either flushes when the turn ends or is steered in explicitly
    // from the queued-message row.
    const canSubmit = (input.trim().length > 0 || attachments.length > 0) && !!selectedModel && !isSubmitting;

    const handleFormSubmit = (e: FormEvent<HTMLFormElement>) => {
        e.preventDefault();
        onSubmit();
    };

    const submitStatus = isSubmitting ? 'submitted' : errorMode ? 'error' : 'ready';

    return (
        <div
            className={cn('composer-shared relative', className)}
            data-appshot-drop-target="true"
            onKeyDown={
                replyTo && onCancelReply
                    ? e => {
                          // Pickers consume their own Esc first (capture phase).
                          if (e.key === 'Escape' && !e.defaultPrevented && !e.nativeEvent.isComposing) {
                              e.preventDefault();
                              onCancelReply();
                          }
                      }
                    : undefined
            }
        >
            {overlay}
            {/* Above the input, inside the conversation column — the strip used to
                float over the window and cover the header. */}
            <GoalLoopIndicator />
            <PromptInput
                // Pages find this form to auto-submit slash-command / selection-action
                // content (`form[data-slot="prompt-input"]`).
                data-slot="prompt-input"
                onSubmit={handleFormSubmit}
                onFileDrop={onFileSelect}
                accept={acceptedFileTypes}
                maxSizeInMB={maxSizeInMB}
                className={cn('relative bg-transparent', referenceDropActive && 'border-primary', formClassName)}
            >
                {replyTo && onCancelReply && <ComposerReplyBar replyTo={replyTo} onCancel={onCancelReply} />}
                <PromptInputAttachments attachments={attachments} onRemove={onRemoveAttachment} />
                <PromptInputTextarea
                    ref={setTextareaRef}
                    value={input}
                    onChange={e => handleInputChange(e.target.value)}
                    onImagePaste={onImagePaste}
                    placeholder={placeholder}
                    disabled={!selectedModel}
                    resizable={textareaResizable}
                    minHeight={textareaMinHeight}
                    maxHeight={textareaMaxHeight}
                    autoFocus={textareaAutoFocus}
                    onHeightChange={onTextareaHeightChange}
                    submitKey={settings?.keybindings?.sendMessage}
                    useSystemCaret={settings?.ui?.useSystemCaret}
                    skillTokens={slashSelectedSkills}
                    referenceTokens={referenceTokens}
                />
                <PromptInputToolbar>
                    <PromptInputTools>
                        <GoalLoopComposerAction model={selectedModel} disabled={isStreaming || isSubmitting} />
                        <PromptInputFileUpload
                            onFileSelect={onFileSelect}
                            disabled={!selectedModel || isStreaming || isSubmitting}
                            accept={acceptedFileTypes}
                            maxSizeInMB={maxSizeInMB}
                        />
                        {supportsTools && (
                            <WorkspaceSelectorAction
                                currentWorkspaceId={workspaceId}
                                threadHasMessages={threadHasMessages}
                                onWorkspaceChange={onWorkspaceChange}
                                disabled={isStreaming || isSubmitting}
                                enableArtifacts={enableArtifacts}
                                onArtifactsChange={onArtifactsChange}
                                useWorktree={useWorktree}
                                onUseWorktreeChange={onUseWorktreeChange}
                            />
                        )}
                        {/* Hairline between what you give the model (attachments,
                            workspace) and how it runs (tools, skills, thinking, model). */}
                        <div aria-hidden className="mx-0.5 h-4 w-px shrink-0 bg-border/70" />
                        {supportsTools && (
                            <CapabilitiesAction
                                selectedTools={selectedTools}
                                onToolsChange={onToolsChange}
                                selectedMCPServers={selectedMCPServers}
                                onMCPServersChange={onMCPServersChange}
                                toolsCompactView={toolsCompactView}
                                onToolsCompactViewChange={onToolsCompactViewChange}
                                selectedSkillIds={selectedSkillIds}
                                onSkillsChange={onSkillsChange}
                                disabled={isStreaming || isSubmitting}
                            />
                        )}
                        {supportsReasoning && (
                            <ReasoningEffortAction
                                value={reasoningEffort}
                                onChange={onReasoningEffortChange}
                                disabled={isStreaming || isSubmitting}
                                availableEfforts={availableEfforts}
                                fast={effectiveFast}
                                onFastChange={supportsFast ? onFastModeChange : undefined}
                            />
                        )}
                        {supportsImageOutput && (
                            <ImageAspectAction
                                value={settings?.imageGen?.aspectRatio || 'auto'}
                                onChange={aspectRatio => updateSettings({ imageGen: { ...settings?.imageGen, aspectRatio } })}
                                disabled={isStreaming || isSubmitting}
                                model={selectedModel}
                            />
                        )}
                        <SafePromptInputModelCombobox value={selectedModel} onValueChange={onModelChange} models={modelOptions} />
                        {toolsExtras}
                    </PromptInputTools>
                    <div className="ml-auto flex shrink-0 items-center gap-1 pr-0.5">
                        {rightExtras}
                        <IncognitoAction value={isIncognito} onChange={onIncognitoChange} disabled={isStreaming || isSubmitting} />
                        <SpeechInputAction
                            onTranscript={text => {
                                onInputChange(input ? `${input} ${text}` : text);
                            }}
                            disabled={isStreaming || isSubmitting}
                        />
                        {isStreaming && onStop ? (
                            <>
                                <Tooltip>
                                    <TooltipTrigger asChild>
                                        <PromptInputSubmit
                                            className="prompt-submit-button"
                                            status="streaming"
                                            type="button"
                                            onClick={onStop}
                                            aria-label={t('chat.stopGeneration')}
                                        />
                                    </TooltipTrigger>
                                    <TooltipContent side="top">
                                        <span>{t('chat.stopGeneration')}</span>
                                    </TooltipContent>
                                </Tooltip>
                                {canSubmit && (
                                    <Tooltip>
                                        <TooltipTrigger asChild>
                                            <PromptInputSubmit
                                                className="prompt-submit-button"
                                                status="ready"
                                                disabled={false}
                                                aria-label={t('chat.queueMessage')}
                                            />
                                        </TooltipTrigger>
                                        <TooltipContent side="top">
                                            <span>{t('chat.queueMessageHint')}</span>
                                        </TooltipContent>
                                    </Tooltip>
                                )}
                            </>
                        ) : (
                            <PromptInputSubmit
                                className="prompt-submit-button"
                                status={submitStatus}
                                disabled={!canSubmit}
                                aria-label={t('chat.sendMessage')}
                            />
                        )}
                    </div>
                </PromptInputToolbar>
                {slashPicker && (
                    <PromptsPicker
                        open={slashPickerOpen}
                        onOpenChange={handleSlashOpenChange}
                        onSelect={handleSlashSelect}
                        searchValue={slashSearchValue}
                        acpCommands={slashPicker.acpCommands}
                        pluginCommands={pluginCommands}
                        builtInCommands={slashPicker.builtInCommands}
                        skills={enabledSkills}
                    />
                )}
                {referencePicker && (
                    <ReferencePicker
                        open={refPickerOpen}
                        onOpenChange={setRefPickerOpen}
                        onSelect={handleReferenceSelect}
                        onKindPick={handleReferenceKindPick}
                        onKindClear={handleReferenceKindClear}
                        searchValue={refSearchValue}
                        threadId={referencePicker.threadId}
                        workspaceId={referencePicker.workspaceId}
                    />
                )}
                {children}
            </PromptInput>
        </div>
    );
}

// Memoized so streaming deltas (which re-render Chat, the parent) don't re-render
// the whole composer subtree. Every prop from Chat is kept referentially stable
// across deltas (ref-pattern callbacks + memoized elements + stable slashPicker),
// so the default shallow compare bails. Verified: 0 composer re-renders during
// active streaming (was ~982 per generation).
export const ChatComposer = memo(ChatComposerInner);
