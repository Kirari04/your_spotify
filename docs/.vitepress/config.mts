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
      { text: 'Install', link: '/installation' },
      { text: 'Dashboard', link: '/dashboard' },
      { text: 'Screenshots', link: '/screenshots' },
    ],
    sidebar: [
      {
        text: 'Get started',
        items: [
          { text: 'Install with Docker Compose', link: '/installation' },
          { text: 'Use the dashboard', link: '/dashboard' },
          { text: 'Import listening history', link: '/imports' },
          { text: 'Screenshots', link: '/screenshots' },
        ],
      },
      {
        text: 'Maintain your instance',
        items: [
          { text: 'Deployment and configuration', link: '/go-rewrite' },
          { text: 'Back up and update', link: '/backup' },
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
