package app

// p1PlBarFilter sits between a plugin_statusbar_update and the status bar.
// It passes everything through; the e2e build swaps it to drop the sandbox's
// fixture plugins (testdata/plugins, which the runner installs into every
// test's sandbox) in tests that are not about plugins, whose Electron
// references have no plugins and so no "BR ready" / "F2 ready" items.
var p1PlBarFilter = func(items []qwPlStatusItem) []qwPlStatusItem { return items }
