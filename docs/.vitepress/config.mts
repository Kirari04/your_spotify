import { defineConfig } from 'vitepress'
import { groupIconMdPlugin, groupIconVitePlugin } from 'vitepress-plugin-group-icons'
import { tabsMarkdownPlugin } from 'vitepress-plugin-tabs'

const repository = 'https://github.com/Kirari04/your_spotify'
const base = '/your_spotify/'

export default defineConfig({
  title: 'YourSpotify',
  description: 'Documentation for the self-hosted Spotify listening dashboard.',
  base,
  head: [['link', { rel: 'icon', type: 'image/svg+xml', href: `${base}logo.svg` }]],
  markdown: {
    config(md) {
      md.use(tabsMarkdownPlugin)
      md.use(groupIconMdPlugin, { titleBar: { includeSnippet: true } })
    },
  },
  vite: {
    plugins: [
      groupIconVitePlugin({
        customIcon: {
          docker: 'logos:docker-icon',
          nginx: 'logos:nginx',
        },
      }),
    ],
  },
  themeConfig: {
    logo: '/logo.svg',
    nav: [
      { text: 'Get started', link: '/installation' },
      { text: 'Dashboard', link: '/dashboard' },
      { text: 'Screenshots', link: '/screenshots' },
    ],
    sidebar: [
      {
        text: 'Get started',
        items: [
          { text: 'Install YourSpotify', link: '/installation' },
          { text: 'Import listening history', link: '/imports' },
          { text: 'Use the dashboard', link: '/dashboard' },
          { text: 'Screenshots', link: '/screenshots' },
        ],
      },
      {
        text: 'Help',
        items: [
          { text: 'Troubleshooting', link: '/installation#troubleshooting' },
          { text: 'Glossary', link: '/glossary' },
        ],
      },
      {
        text: 'Maintain your instance',
        items: [
          { text: 'Back up and update', link: '/backup' },
          { text: 'Deployment and configuration', link: '/go-rewrite' },
          { text: 'Migrate from MongoDB', link: '/migration' },
        ],
      },
      {
        text: 'Project',
        items: [{ text: 'About this fork', link: '/about' }],
      },
    ],
    search: { provider: 'local' },
    socialLinks: [{ icon: 'github', link: repository }],
    editLink: {
      pattern: `${repository}/edit/main/docs/:path`,
      text: 'Edit this page on GitHub',
    },
  },
})
