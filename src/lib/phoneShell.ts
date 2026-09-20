// Is the renderer running inside the iOS shell?
//
// The iOS runtime stamps `document.body.dataset.platform = 'ios'` after the
// module graph has evaluated, so this must be called at render time — never
// captured into a module-level constant.
export const isPhoneShell = (): boolean => typeof document !== 'undefined' && document.body.dataset.platform === 'ios';
