const path = require('node:path');
const { MakerSquirrel } = require('@electron-forge/maker-squirrel');
const { MakerZIP } = require('@electron-forge/maker-zip');
const { MakerDMG } = require('@electron-forge/maker-dmg');
const { MakerDeb } = require('@electron-forge/maker-deb');
const { PublisherGithub } = require('@electron-forge/publisher-github');

const ICONS_DIR = path.resolve(__dirname, 'public', 'AppIcons');
const ICONS = {
    base: path.join(ICONS_DIR, 'alma'),
    icns: path.join(ICONS_DIR, 'alma.icns'),
    ico: path.join(ICONS_DIR, 'alma.ico'),
    png: path.join(ICONS_DIR, 'alma.png'),
};

module.exports = {
    packagerConfig: {
        asar: true,
        icon: ICONS.base,
    },
    rebuildConfig: {
        onlyModules: ['better-sqlite3'],
    },
    makers: [
        new MakerSquirrel({
            setupIcon: ICONS.ico,
        }),
        new MakerDMG({
            icon: ICONS.icns,
        }),
        new MakerZIP({ platforms: ['darwin', 'linux'] }),
        new MakerDeb({
            options: {
                icon: ICONS.png,
            },
        })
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
