const commands = [
  'init', 'repo', 'import', 'add', 'rm', 'update', 'pin', 'pair', 'search', 'info', 'why', 'ls', 'audit', 'diff',
  'install', 'play', 'launcher', 'run', 'capture', 'export', 'site', 'java', 'memory', 'config', 'completion',
];

const sidebar = [
  { label: 'packdex', link: '/' },
  { label: 'Install', link: '/install' },
  { label: 'Guides', items: [
    { label: 'Importing', link: '/guides/importing' },
    { label: 'Default options', link: '/guides/default-options' },
    { label: 'Exporting', link: '/guides/exporting' },
    { label: 'Publishing a page', link: '/guides/publishing-a-page' },
    { label: 'Servers', link: '/guides/servers' },
    { label: 'Configuration', link: '/configuration' },
  ] },
  { label: 'Commands', items: [
    { label: 'Overview', link: '/commands' },
    ...commands.map((name) => ({ label: name, link: `/commands/${name}` })),
  ] },
  { label: 'Manifest reference', link: '/reference/manifest' },
  { label: 'Contributing', link: '/contributing' },
];

export default sidebar;
