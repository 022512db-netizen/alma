// Origin's electron-builder.yml, cut to what the takeover e2e needs: the
// same appId, productName, artifact names, NSIS options, protocol and
// generic publish (to the e2e's local feed instead of updates.alma.now).
const name = '${name}-${version}-${os}-${arch}.${ext}';
module.exports = {
    // Z1_APP_ID, Z1_PRODUCT, Z1_SCHEME: another identity, for
    // fa6-machine-takeover-win.ps1 on a machine with a real per-machine Alma.
    appId: process.env.Z1_APP_ID || 'com.yetone.alma',
    productName: process.env.Z1_PRODUCT || 'Alma',
    protocols: [{ name: 'Alma', schemes: [process.env.Z1_SCHEME || 'alma'] }],
    directories: { output: process.env.Z1_OUT || 'dist', buildResources: 'build' },
    npmRebuild: false,
    files: ['out/**/*', 'index.html', 'package.json'],
    mac: { target: ['dir'], identity: null, hardenedRuntime: false, artifactName: name },
    win: { target: [{ target: 'nsis', arch: ['x64'] }], artifactName: name },
    nsis: {
        oneClick: false,
        perMachine: false,
        allowToChangeInstallationDirectory: true,
        deleteAppDataOnUninstall: false,
        include: 'build/z1-installer.nsh',
    },
    linux: { target: ['deb', 'AppImage'], artifactName: name, category: 'Utility', maintainer: 'yetone <e2e@invalid.example>' },
    publish: { provider: 'generic', url: process.env.Z1_FEED_URL || 'http://127.0.0.1:24871/', useMultipleRangeRequest: false },
};
