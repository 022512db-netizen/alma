import { EditorView } from '@uiw/react-codemirror';
import { tags as t } from '@lezer/highlight';
import { HighlightStyle, syntaxHighlighting } from '@codemirror/language';

// Colors matching Alma's dark theme
const colors = {
    background: '#282c34',
    foreground: '#abb2bf',
    selection: '#3e4451',
    cursor: '#528bff',
    cursorLine: '#2c323c',
    lineNumber: '#4b5263',
    lineNumberActive: '#636d83',
    accent: '#98c379',
    accentDim: 'rgba(152, 195, 121, 0.25)',
    keyword: '#c678dd',
    string: '#98c379',
    number: '#d19a66',
    comment: '#5c6370',
    function: '#61afef',
    variable: '#e06c75',
    operator: '#56b6c2',
    bracket: '#abb2bf',
};

export const liveCodingTheme = EditorView.theme(
    {
        '&': {
            color: colors.foreground,
            backgroundColor: colors.background,
            fontSize: '14px',
            fontFamily: 'ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, "Liberation Mono", monospace',
        },
        '.cm-content': {
            padding: '12px 0',
            caretColor: colors.cursor,
        },
        '.cm-cursor, .cm-dropCursor': {
            borderLeftColor: colors.cursor,
            borderLeftWidth: '2px',
        },
        '&.cm-focused .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection': {
            backgroundColor: colors.selection,
        },
        '.cm-activeLine': {
            backgroundColor: colors.cursorLine,
        },
        '.cm-selectionMatch': {
            backgroundColor: colors.selection,
        },
        '.cm-gutters': {
            backgroundColor: colors.background,
            color: colors.lineNumber,
            border: 'none',
            paddingRight: '8px',
        },
        '.cm-activeLineGutter': {
            backgroundColor: colors.cursorLine,
            color: colors.lineNumberActive,
        },
        '.cm-lineNumbers .cm-gutterElement': {
            paddingLeft: '12px',
            paddingRight: '8px',
        },
        '.cm-foldPlaceholder': {
            backgroundColor: 'transparent',
            border: 'none',
            color: colors.comment,
        },
        '.cm-tooltip': {
            backgroundColor: '#1e2127',
            border: '1px solid #3e4451',
            borderRadius: '4px',
        },
        '.cm-tooltip-autocomplete': {
            '& > ul': {
                fontFamily: 'inherit',
            },
            '& > ul > li': {
                padding: '4px 8px',
            },
            '& > ul > li[aria-selected]': {
                backgroundColor: colors.selection,
                color: colors.foreground,
            },
        },
        '.cm-scroller': {
            overflow: 'auto',
            lineHeight: '1.6',
        },
        // Live coding specific styles
        '.cm-live-playhead': {
            position: 'absolute',
            width: '1px',
            backgroundColor: colors.accent,
            boxShadow: `0 0 6px ${colors.accentDim}`,
            pointerEvents: 'none',
            zIndex: 100,
        },
        '.cm-live-playhead::before': {
            content: '""',
            position: 'absolute',
            top: '-3px',
            left: '-2px',
            width: '5px',
            height: '5px',
            borderRadius: '50%',
            backgroundColor: colors.accent,
        },
        '.cm-token-active': {
            transform: 'scale(1.05)',
            textShadow: `0 0 4px ${colors.accentDim}`,
            transition: 'all 0.08s cubic-bezier(0.16, 1, 0.3, 1)',
        },
        '.cm-token-played': {
            opacity: '0.35',
        },
        '.cm-nested-active': {
            backgroundColor: 'rgba(152, 195, 121, 0.03)',
            borderRadius: '3px',
        },
    },
    { dark: true }
);

export const liveCodingHighlightStyle = HighlightStyle.define([
    { tag: t.keyword, color: colors.keyword },
    { tag: t.operator, color: colors.operator },
    { tag: t.special(t.variableName), color: colors.function },
    { tag: t.typeName, color: colors.function },
    { tag: t.atom, color: colors.number },
    { tag: t.number, color: colors.number },
    { tag: t.definition(t.variableName), color: colors.variable },
    { tag: t.string, color: colors.string },
    { tag: t.special(t.string), color: colors.string },
    { tag: t.comment, color: colors.comment, fontStyle: 'italic' },
    { tag: t.variableName, color: colors.foreground },
    { tag: t.tagName, color: colors.variable },
    { tag: t.attributeName, color: colors.number },
    { tag: t.attributeValue, color: colors.string },
    { tag: t.content, color: colors.foreground },
    { tag: t.heading, color: colors.function, fontWeight: 'bold' },
    { tag: t.meta, color: colors.comment },
    { tag: t.function(t.variableName), color: colors.function },
    { tag: t.function(t.propertyName), color: colors.function },
    { tag: t.propertyName, color: colors.variable },
    { tag: t.bracket, color: colors.bracket },
    { tag: t.paren, color: colors.bracket },
    { tag: t.squareBracket, color: colors.bracket },
    { tag: t.angleBracket, color: colors.bracket },
    { tag: t.brace, color: colors.bracket },
]);

export const liveCodingExtensions = [liveCodingTheme, syntaxHighlighting(liveCodingHighlightStyle)];

// Light theme variant
const lightColors = {
    background: '#fafafa',
    foreground: '#383a42',
    selection: '#e5e5e6',
    cursor: '#526fff',
    cursorLine: '#f0f0f0',
    lineNumber: '#9d9d9f',
    lineNumberActive: '#383a42',
    accent: '#50a14f',
    accentDim: 'rgba(80, 161, 79, 0.25)',
    keyword: '#a626a4',
    string: '#50a14f',
    number: '#986801',
    comment: '#a0a1a7',
    function: '#4078f2',
    variable: '#e45649',
    operator: '#0184bc',
    bracket: '#383a42',
};

export const liveCodingLightTheme = EditorView.theme(
    {
        '&': {
            color: lightColors.foreground,
            backgroundColor: lightColors.background,
            fontSize: '14px',
            fontFamily: 'ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, "Liberation Mono", monospace',
        },
        '.cm-content': {
            padding: '12px 0',
            caretColor: lightColors.cursor,
        },
        '.cm-cursor, .cm-dropCursor': {
            borderLeftColor: lightColors.cursor,
            borderLeftWidth: '2px',
        },
        '&.cm-focused .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection': {
            backgroundColor: lightColors.selection,
        },
        '.cm-activeLine': {
            backgroundColor: lightColors.cursorLine,
        },
        '.cm-selectionMatch': {
            backgroundColor: lightColors.selection,
        },
        '.cm-gutters': {
            backgroundColor: lightColors.background,
            color: lightColors.lineNumber,
            border: 'none',
            paddingRight: '8px',
        },
        '.cm-activeLineGutter': {
            backgroundColor: lightColors.cursorLine,
            color: lightColors.lineNumberActive,
        },
        '.cm-lineNumbers .cm-gutterElement': {
            paddingLeft: '12px',
            paddingRight: '8px',
        },
        '.cm-foldPlaceholder': {
            backgroundColor: 'transparent',
            border: 'none',
            color: lightColors.comment,
        },
        '.cm-tooltip': {
            backgroundColor: '#ffffff',
            border: '1px solid #e5e5e6',
            borderRadius: '4px',
        },
        '.cm-tooltip-autocomplete': {
            '& > ul': {
                fontFamily: 'inherit',
            },
            '& > ul > li': {
                padding: '4px 8px',
            },
            '& > ul > li[aria-selected]': {
                backgroundColor: lightColors.selection,
                color: lightColors.foreground,
            },
        },
        '.cm-scroller': {
            overflow: 'auto',
            lineHeight: '1.6',
        },
        '.cm-live-playhead': {
            position: 'absolute',
            width: '1px',
            backgroundColor: lightColors.accent,
            boxShadow: `0 0 6px ${lightColors.accentDim}`,
            pointerEvents: 'none',
            zIndex: 100,
        },
        '.cm-live-playhead::before': {
            content: '""',
            position: 'absolute',
            top: '-3px',
            left: '-2px',
            width: '5px',
            height: '5px',
            borderRadius: '50%',
            backgroundColor: lightColors.accent,
        },
        '.cm-token-active': {
            transform: 'scale(1.05)',
            textShadow: `0 0 4px ${lightColors.accentDim}`,
            transition: 'all 0.08s cubic-bezier(0.16, 1, 0.3, 1)',
        },
        '.cm-token-played': {
            opacity: '0.35',
        },
        '.cm-nested-active': {
            backgroundColor: 'rgba(80, 161, 79, 0.03)',
            borderRadius: '3px',
        },
    },
    { dark: false }
);

export const liveCodingLightHighlightStyle = HighlightStyle.define([
    { tag: t.keyword, color: lightColors.keyword },
    { tag: t.operator, color: lightColors.operator },
    { tag: t.special(t.variableName), color: lightColors.function },
    { tag: t.typeName, color: lightColors.function },
    { tag: t.atom, color: lightColors.number },
    { tag: t.number, color: lightColors.number },
    { tag: t.definition(t.variableName), color: lightColors.variable },
    { tag: t.string, color: lightColors.string },
    { tag: t.special(t.string), color: lightColors.string },
    { tag: t.comment, color: lightColors.comment, fontStyle: 'italic' },
    { tag: t.variableName, color: lightColors.foreground },
    { tag: t.tagName, color: lightColors.variable },
    { tag: t.attributeName, color: lightColors.number },
    { tag: t.attributeValue, color: lightColors.string },
    { tag: t.content, color: lightColors.foreground },
    { tag: t.heading, color: lightColors.function, fontWeight: 'bold' },
    { tag: t.meta, color: lightColors.comment },
    { tag: t.function(t.variableName), color: lightColors.function },
    { tag: t.function(t.propertyName), color: lightColors.function },
    { tag: t.propertyName, color: lightColors.variable },
    { tag: t.bracket, color: lightColors.bracket },
    { tag: t.paren, color: lightColors.bracket },
    { tag: t.squareBracket, color: lightColors.bracket },
    { tag: t.angleBracket, color: lightColors.bracket },
    { tag: t.brace, color: lightColors.bracket },
]);

export const liveCodingLightExtensions = [liveCodingLightTheme, syntaxHighlighting(liveCodingLightHighlightStyle)];
