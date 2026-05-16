# iPhone Mirroring

Bundle: `com.apple.ScreenContinuity`

For text entry:

- Click the iPhone text field first.
- Use `type_text` with `bundle: "com.apple.ScreenContinuity"` and leave `input_method` as `auto`.
- Do not type literal text with repeated `press_key` calls. iPhone Mirroring usually ignores per-pid Unicode keyboard events and expects a foreground paste-style input path.

`type_text` auto mode briefly activates iPhone Mirroring, sends the text via clipboard paste, then restores the previous frontmost app and clipboard contents.
