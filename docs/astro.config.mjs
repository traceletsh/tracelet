import starlight from '@astrojs/starlight'
import { defineConfig } from 'astro/config'

export default defineConfig({
  site: 'https://docs.tracelet.sh',
  devToolbar: { enabled: false },
  integrations: [
    starlight({
      title: 'Tracelet',
      logo: { src: './src/assets/logo.svg' },
      favicon: '/favicon.svg',
      social: [{ icon: 'github', label: 'GitHub', href: 'https://github.com/traceletsh/tracelet' }],
      editLink: { baseUrl: 'https://github.com/traceletsh/tracelet/edit/main/docs/' },
      customCss: ['./src/styles/theme.css'],
      head: [
        { tag: 'meta', attrs: { property: 'og:image', content: 'https://tracelet.sh/og.png' } },
        { tag: 'meta', attrs: { name: 'twitter:card', content: 'summary_large_image' } },
      ],
      sidebar: [
        { label: 'Start', items: ['index', 'coming-from-sentry'] },
        {
          label: 'Send data',
          items: [
            'sentry-sdks',
            'opentelemetry',
            'traces',
            'logs',
            'crons',
            'uptime',
            'source-maps',
          ],
        },
        { label: 'Usage', items: ['alerts', 'accounts', 'api-tokens'] },
        {
          label: 'Self-hosting',
          items: [
            'self-hosting/install',
            'self-hosting/configuration',
            'self-hosting/accounts',
            'self-hosting/upgrading',
          ],
        },
      ],
    }),
  ],
})
