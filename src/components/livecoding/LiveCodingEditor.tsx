import { forwardRef, useCallback, useImperativeHandle, useRef, useEffect } from 'react';
import CodeMirror, { ReactCodeMirrorRef } from '@uiw/react-codemirror';
import { javascript } from '@codemirror/lang-javascript';
import { keymap } from '@uiw/react-codemirror';
import { useTheme } from '@/hooks';
import { liveCodingExtensions, liveCodingLightExtensions } from '@/lib/strudel/codemirror-theme';
import { strudelHighlightExtension, updateMiniLocations, updateActiveLocations } from '@/lib/strudel/codemirror-highlight';
import type { MiniLocation } from '@/lib/strudel/engine';

export interface LiveCodingEditorRef {
    getValue: () => string;
    setValue: (value: string) => void;
    focus: () => void;
    setMiniLocations: (locations: MiniLocation[]) => void;
    setActiveLocations: (activeIds: Set<string>) => void;
}

export interface LiveCodingEditorProps {
    value: string;
    onChange: (value: string) => void;
    onEvaluate?: () => void;
}

export const LiveCodingEditor = forwardRef<LiveCodingEditorRef, LiveCodingEditorProps>(function LiveCodingEditor({ value, onChange, onEvaluate }, ref) {
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';
    const editorRef = useRef<ReactCodeMirrorRef>(null);

    useImperativeHandle(ref, () => ({
        getValue: () => editorRef.current?.view?.state.doc.toString() || '',
        setValue: (newValue: string) => {
            const view = editorRef.current?.view;
            if (view) {
                view.dispatch({
                    changes: {
                        from: 0,
                        to: view.state.doc.length,
                        insert: newValue,
                    },
                });
            }
        },
        focus: () => {
            editorRef.current?.view?.focus();
        },
        setMiniLocations: (locations: MiniLocation[]) => {
            const view = editorRef.current?.view;
            if (view) {
                updateMiniLocations(view, locations);
            }
        },
        setActiveLocations: (activeIds: Set<string>) => {
            const view = editorRef.current?.view;
            if (view) {
                updateActiveLocations(view, activeIds);
            }
        },
    }));

    const handleChange = useCallback(
        (newValue: string) => {
            onChange(newValue);
        },
        [onChange]
    );

    // Create evaluate keymap
    const evaluateKeymap = keymap.of([
        {
            key: 'Mod-Enter',
            run: () => {
                onEvaluate?.();
                return true;
            },
        },
        {
            key: 'Shift-Enter',
            run: () => {
                onEvaluate?.();
                return true;
            },
        },
    ]);

    // Auto-focus on mount
    useEffect(() => {
        setTimeout(() => {
            editorRef.current?.view?.focus();
        }, 100);
    }, []);

    return (
        <CodeMirror
            ref={editorRef}
            value={value}
            onChange={handleChange}
            extensions={[javascript(), evaluateKeymap, strudelHighlightExtension, ...(isDark ? liveCodingExtensions : liveCodingLightExtensions)]}
            theme="none"
            basicSetup={{
                lineNumbers: true,
                highlightActiveLineGutter: true,
                highlightActiveLine: true,
                foldGutter: true,
                autocompletion: true,
                bracketMatching: true,
                closeBrackets: true,
                indentOnInput: true,
            }}
            className="h-full overflow-auto"
            style={{ height: '100%' }}
        />
    );
});

export default LiveCodingEditor;
