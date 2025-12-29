import { defineConfig } from 'vitepress'

export default defineConfig({
  title: 'Alma Docs',
  description: 'Documentation for Alma - Elegant AI Provider Orchestration',
  base: '/docs/',
  outDir: '../docs',

  head: [
    ['link', { rel: 'icon', href: '/docs/logo.png' }],
  ],

  themeConfig: {
    logo: '/logo.png',
    siteTitle: 'Alma',

    nav: [
      { text: 'Guide', link: '/guide/' },
      { text: 'Features', link: '/features/' },
      { text: 'Providers', link: '/providers/' },
      { text: 'Settings', link: '/settings/' },
      { text: 'API', link: '/api/' },
      { text: 'Home', link: 'https://alma.now' },
    ],

    sidebar: {
      '/guide/': [
        {
          text: 'Getting Started',
          items: [
            { text: 'Introduction', link: '/guide/' },
            { text: 'Installation', link: '/guide/installation' },
            { text: 'Quick Start', link: '/guide/quick-start' },
          ]
        },
        {
          text: 'Basics',
          items: [
            { text: 'Chat Interface', link: '/guide/chat' },
            { text: 'Managing Threads', link: '/guide/threads' },
            { text: 'Keyboard Shortcuts', link: '/guide/shortcuts' },
          ]
        }
      ],
      '/features/': [
        {
          text: 'Core Features',
          items: [
            { text: 'Overview', link: '/features/' },
            { text: 'Memory System', link: '/features/memory' },
            { text: 'Tool Use', link: '/features/tools' },
            { text: 'Workspaces', link: '/features/workspaces' },
          ]
        },
        {
          text: 'Advanced Features',
          items: [
            { text: 'Artifacts & Preview', link: '/features/artifacts' },
            { text: 'MCP Integration', link: '/features/mcp' },
            { text: 'Prompt Apps', link: '/features/prompt-apps' },
            { text: 'Skills', link: '/features/skills' },
            { text: 'Extended Thinking', link: '/features/reasoning' },
          ]
        }
      ],
      '/providers/': [
        {
          text: 'AI Providers',
          items: [
            { text: 'Overview', link: '/providers/' },
            { text: 'OpenAI', link: '/providers/openai' },
            { text: 'Anthropic', link: '/providers/anthropic' },
            { text: 'Google Gemini', link: '/providers/google' },
            { text: 'DeepSeek', link: '/providers/deepseek' },
            { text: 'Azure OpenAI', link: '/providers/azure' },
            { text: 'OpenRouter', link: '/providers/openrouter' },
            { text: 'Custom Providers', link: '/providers/custom' },
          ]
        }
      ],
      '/settings/': [
        {
          text: 'Settings',
          items: [
            { text: 'Overview', link: '/settings/' },
            { text: 'General', link: '/settings/general' },
            { text: 'Chat', link: '/settings/chat' },
            { text: 'Memory', link: '/settings/memory' },
            { text: 'Themes', link: '/settings/themes' },
            { text: 'Network', link: '/settings/network' },
            { text: 'Advanced', link: '/settings/advanced' },
          ]
        }
      ],
      '/api/': [
        {
          text: 'API Reference',
          items: [
            { text: 'Overview', link: '/api/' },
            { text: 'REST API', link: '/api/rest' },
            { text: 'WebSocket', link: '/api/websocket' },
          ]
        }
      ],
    },

    socialLinks: [
      { icon: 'github', link: 'https://github.com/yetone/alma-releases' },
      { icon: 'discord', link: 'https://discord.gg/h5brCvjVDM' },
    ],

    footer: {
      message: 'Released under the MIT License.',
      copyright: 'Copyright © 2025 Alma'
    },

    search: {
      provider: 'local'
    },

  },

  locales: {
    root: {
      label: 'English',
      lang: 'en'
    },
    zh: {
      label: '中文',
      lang: 'zh',
      link: '/zh/'
    }
  }
})
