// The runtime packages almapack installs next to the e2e's server: the
// natives its load check needs (versions from origin's package.json).
const RUNTIME_PACKAGES = [
    'better-sqlite3',
    'node-pty',
    '@napi-rs/canvas',
    'sqlite-vec',
];
