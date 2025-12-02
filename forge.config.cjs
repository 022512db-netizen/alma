const { MakerSquirrel } = require('@electron-forge/maker-squirrel');
const { MakerZIP } = require('@electron-forge/maker-zip');
const { MakerDMG } = require('@electron-forge/maker-dmg');
const { MakerDeb } = require('@electron-forge/maker-deb');
const { PublisherGithub } = require('@electron-forge/publisher-github');

module.exports = {
    packagerConfig: {
        asar: true,
    },
    rebuildConfig: {
        onlyModules: ['better-sqlite3'],
    },
    makers: [
        new MakerSquirrel({}),
        new MakerDMG({}),
        new MakerZIP({ platforms: ['darwin', 'linux'] }),
        new MakerDeb({})
    ],
    publishers: [
        new PublisherGithub({
            repository: {
                owner: 'yetone',
                name: 'alma',
            },
            draft: false,
            prerelease: false,
        }),
    ],
    plugins: [
        {
            name: '@electron-forge/plugin-vite',
            config: {
                build: [
                    {
                        entry: 'electron/main.ts',
                        config: 'vite.main.config.ts',
                        target: 'main',
                    },
                    {
                        entry: 'electron/preload.ts',
                        config: 'vite.preload.config.ts',
                        target: 'preload',
                    },
                ],
                renderer: [
                    {
                        name: 'main_window',
                        config: 'vite.config.ts',
                    },
                ],
            },
        },
    ],
};
