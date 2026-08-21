import { useCallback, useEffect, useState } from 'react';
import { useSetAtom } from 'jotai';
import { Check, FlaskConical, X } from 'lucide-react';
import { toast } from 'sonner';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import { referencesApiClient, type ReadyRecipe } from '@/services';
import { composerPrefillAtom, makeComposerPrefill } from '@/atoms/composerPrefill';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';
import type { BroadcastMessage } from '@/types';

/**
 * 合成配方表 banner — a quiet, dismissible pill above the composer that
 * appears when one of the preset recipes' slots are all filled by this
 * thread's own events. 提取 prefills the composer with a materials-referencing
 * extraction prompt (the AI only runs when the user sends it); 忽略 silences
 * that recipe for this thread permanently.
 */
export function RecipeReadyBanner({ threadId }: { threadId: string | null | undefined }) {
    const { t } = useI18n();
    const [recipes, setRecipes] = useState<ReadyRecipe[]>([]);
    const setPrefill = useSetAtom(composerPrefillAtom);

    // Rehydrate on thread open.
    useEffect(() => {
        setRecipes([]);
        if (!threadId) return;
        let cancelled = false;
        referencesApiClient
            .getRecipes(threadId)
            .then(r => {
                if (!cancelled) setRecipes(r.open);
            })
            .catch(() => {});
        return () => {
            cancelled = true;
        };
    }, [threadId]);

    // Live: recipe_ready broadcasts at turn end.
    useEffect(() => {
        if (!threadId) return;
        return chatThreadManager.addListener((message: BroadcastMessage) => {
            if (message.type !== 'recipe_ready') return;
            const data = message.data as { threadId?: string; recipe?: ReadyRecipe };
            if (data?.threadId !== threadId || !data.recipe) return;
            setRecipes(prev => (prev.some(r => r.id === data.recipe!.id) ? prev : [...prev, data.recipe!]));
        });
    }, [threadId]);

    const dismiss = useCallback(
        async (recipeId: string) => {
            setRecipes(prev => prev.filter(r => r.id !== recipeId));
            if (threadId) await referencesApiClient.setRecipeState(threadId, recipeId, 'dismissed').catch(() => {});
        },
        [threadId]
    );

    const extract = useCallback(
        async (recipe: ReadyRecipe) => {
            // Prefill only — the model runs when the user reviews and sends.
            setPrefill(makeComposerPrefill(recipe.extractPrompt));
            setRecipes(prev => prev.filter(r => r.id !== recipe.id));
            if (threadId) await referencesApiClient.setRecipeState(threadId, recipe.id, 'extracted').catch(() => {});
            toast.message(t('references.recipes.prefilled'));
        },
        [threadId, setPrefill, t]
    );

    if (!threadId || recipes.length === 0) return null;
    const recipe = recipes[0];

    return (
        <div
            className={cn(
                'mx-auto mb-2 flex w-full max-w-[720px] items-center gap-2.5 rounded-xl border border-border/70 bg-popover/90 px-3 py-2 shadow-sm backdrop-blur'
            )}
        >
            <FlaskConical size={15} className="shrink-0 text-primary/80" />
            <div className="min-w-0 flex-1 text-left">
                <div className="truncate text-xs font-medium text-foreground">{t('references.recipes.ready', { title: recipe.title })}</div>
                <div className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[10px] text-muted-foreground">
                    {recipe.slots.map(slot => (
                        <span key={slot.key} className="inline-flex items-center gap-0.5">
                            <Check size={9} className="text-primary/70" />
                            {slot.label}
                        </span>
                    ))}
                </div>
            </div>
            <button
                type="button"
                onClick={() => extract(recipe)}
                className="shrink-0 rounded-md border border-primary/40 bg-primary/10 px-2.5 py-1 text-xs font-medium text-primary transition-colors hover:bg-primary/20"
            >
                {t('references.recipes.extract')}
            </button>
            <button
                type="button"
                aria-label={t('references.recipes.dismiss')}
                onClick={() => dismiss(recipe.id)}
                className="flex size-6 shrink-0 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
            >
                <X size={13} />
            </button>
        </div>
    );
}
