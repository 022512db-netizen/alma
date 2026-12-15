package me.yetone.alma.chat

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import me.yetone.alma.networking.AlmaApi

/**
 * Manages in-flight prompt optimization, tap-again cancellation, error
 * reporting, and 1-click Undo back to the exact pre-optimization draft
 * (including Alma inline `@reference` tokens).
 */
class PromptOptimizer {
    var isOptimizing by mutableStateOf(false)
        private set
    var undoOriginal by mutableStateOf<String?>(null)
        private set
    var undoOptimized by mutableStateOf<String?>(null)
        private set
    var undoTokens by mutableStateOf<List<ComposerReferenceToken>>(emptyList())
        private set
    var errorMessage by mutableStateOf<String?>(null)

    val canUndo: Boolean
        get() = !isOptimizing && undoOriginal != null

    private var generation = 0
    private var job: Job? = null

    /** Clears undo state once the user manually edits or clears the optimized draft. */
    fun syncDraft(currentText: String) {
        val expected = undoOptimized
        if (expected != null && currentText != expected) {
            clearUndo()
        }
    }

    fun clearUndo() {
        undoOriginal = null
        undoOptimized = null
        undoTokens = emptyList()
    }

    /** Cancels any in-flight optimization cleanly. */
    fun cancel(clearUndo: Boolean = false) {
        job?.cancel()
        job = null
        if (isOptimizing) {
            generation += 1
            isOptimizing = false
        }
        if (clearUndo) {
            clearUndo()
        }
    }

    /** Pops the saved pre-optimization draft and reference tokens for 1-click Undo. */
    fun popUndo(): Pair<String, List<ComposerReferenceToken>>? {
        val orig = undoOriginal ?: return null
        val saved = undoTokens
        clearUndo()
        return orig to saved
    }

    /** Starts optimization for `draft`, or cancels if already in flight. */
    fun toggleOptimize(
        scope: CoroutineScope,
        draft: String,
        tokens: List<ComposerReferenceToken> = emptyList(),
        run: suspend (String) -> AlmaApi.PromptOptimizeResult,
        currentText: () -> String,
        apply: (String, List<ComposerReferenceToken>) -> Unit,
        onError: ((String) -> Unit)? = null,
    ) {
        if (isOptimizing) {
            cancel(clearUndo = false)
            return
        }
        if (draft.isBlank()) return

        job?.cancel()
        generation += 1
        val gen = generation
        isOptimizing = true
        errorMessage = null
        clearUndo()

        val original = draft
        val savedTokens = tokens.toList()
        val materialized = if (savedTokens.isEmpty()) draft else ComposerReferences.materialize(draft, savedTokens)

        job = scope.launch {
            try {
                val res = run(materialized)
                if (generation != gen) return@launch
                isOptimizing = false
                job = null

                // Do not clobber text the user manually edited or submitted mid-flight.
                if (currentText() != original) return@launch
                if (res.prompt.isBlank()) return@launch

                val (plain, nextTokens) = restoreReferences(res.prompt, savedTokens)
                undoOriginal = original
                undoOptimized = plain
                undoTokens = savedTokens
                apply(plain, nextTokens)
            } catch (e: CancellationException) {
                if (generation == gen) {
                    isOptimizing = false
                    job = null
                }
                throw e
            } catch (e: Throwable) {
                if (generation != gen) return@launch
                isOptimizing = false
                job = null
                val msg = e.message?.trim().takeUnless { it.isNullOrEmpty() } ?: "Failed to optimize prompt"
                errorMessage = msg
                onError?.invoke(msg)
            }
        }
    }

    companion object {
        /** Unmaterializes `@[label](alma://...)` references back into chips while keeping token kinds. */
        fun restoreReferences(
            optimized: String,
            previous: List<ComposerReferenceToken>,
        ): Pair<String, List<ComposerReferenceToken>> {
            val (plain, parsed) = ComposerReferences.unmaterialize(optimized)
            val byUri = previous.associateBy { it.uri }
            val merged = parsed.map { tok ->
                val prev = byUri[tok.uri]
                if (prev != null) ComposerReferenceToken(tok.label, tok.uri, prev.kind) else tok
            }.toMutableList()
            for (prev in previous) {
                if (merged.none { it.uri == prev.uri } && plain.contains("@" + prev.label)) {
                    merged.add(prev)
                }
            }
            return plain to merged
        }
    }
}
