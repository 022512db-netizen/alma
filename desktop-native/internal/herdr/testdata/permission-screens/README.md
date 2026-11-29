Claude Code permission prompts as a herdr pane's screen text (`pane.read`,
source visible), captured from Claude Code 2.1.325/2.1.327 on 2026-11-30.
`<name>-<cols>x<rows>.txt` is the plain text, `.ansi` the same screen with
colors (tmux `capture-pane -e`), `<name>.command` the command the agent ran.

- `heredoc-full-120x75`: the whole panel fits; its rule is 39 rows above the question.
- `heredoc-overflow-112x33`: the same command in a 112-column herdr pane; the
  command runs past the top of the screen (no title, no rule).
- `screenshot-2026-11-30-112x33`: the screen in the 2026-11-30 bug report.
  The rows down to the last dashed line are `heredoc-overflow-112x33`'s; the
  note, the two choices and the keys line are the report's screenshot's, and so are the two rows on top (that
  Claude Code build warned "can't be sure it read this command the way the
  shell will" where this one says "This command requires approval").
- `cjk-narrow-56x30`: Chinese in a 56-column pane, wrapped mid-phrase.
- `long-narrow-50x30`: a long heredoc with tabs, Chinese and long paths in a
  50-column pane: words cut at the edge, the command past the top, a note.
- `rm-note-100x40`: a quoted command, then a quoted note.
