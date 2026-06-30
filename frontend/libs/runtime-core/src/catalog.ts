import type { XalletHostKind, XalletServiceManifest } from './types';

const botStarterFiles = {
  'package.json': JSON.stringify(
    {
      name: 'xallet-bot-starter',
      type: 'module',
      scripts: {
        start: 'node index.js',
      },
      dependencies: {},
    },
    null,
    2,
  ),
  'index.js': [
    "import http from 'node:http';",
    '',
    'const port = Number(process.env.PORT || 3210);',
    'const server = http.createServer((req, res) => {',
    "  res.setHeader('content-type', 'application/json');",
    "  res.end(JSON.stringify({ service: 'bot-builder', ok: true, path: req.url }));",
    '});',
    '',
    "server.listen(port, () => console.log(`Bot Builder listening on ${port}`));",
    "console.log('Replace this stub with Telegram, WhatsApp, Discord, or custom bot logic.');",
    '',
  ].join('\n'),
};

const figurateFiles = {
  'package.json': JSON.stringify(
    {
      name: 'figurate-service',
      type: 'module',
      scripts: {
        start: 'node server.js',
      },
      dependencies: {},
    },
    null,
    2,
  ),
  'server.js': [
    "import http from 'node:http';",
    '',
    'const port = Number(process.env.PORT || 3220);',
    'const server = http.createServer((req, res) => {',
    "  res.setHeader('content-type', 'application/json');",
    "  res.end(JSON.stringify({ service: 'figurate', ok: true, path: req.url }));",
    '});',
    '',
    "server.listen(port, () => console.log(`Figurate service listening on ${port}`));",
    '',
  ].join('\n'),
};

export const xalletServiceCatalog: XalletServiceManifest[] = [
  {
    id: 'xallet.browser-use',
    name: 'Browser Use',
    version: '0.1.0',
    summary: 'Controls browser tabs and page context for Xallet services that need browser automation.',
    category: 'capability',
    capabilities: ['browser-use', 'browser-tabs', 'browser-dom', 'browser-screenshot'],
    hosts: {
      desktop: {
        enabled: true,
        notes: 'Desktop should route browser-use through the local browser bridge or extension host.',
        driver: {
          kind: 'remote-control',
          reason: 'Browser-use is implemented first by the browser extension spoke.',
        },
      },
      'web-extension': {
        enabled: true,
        driver: {
          kind: 'extension-spoke',
          package: '@xallet/xallet-spoke-browser-use',
          permissions: ['tabs', 'activeTab', 'scripting'],
          commands: [
            'open_url',
            'get_active_tab',
            'observe_page',
            'click',
            'type',
            'extract_text',
            'run_script',
            'screenshot',
          ],
          uiPath: 'entrypoints/browser-use-ui/index.html',
        },
      },
    },
  },
  {
    id: 'whatsapp-headless',
    name: 'WhatsApp Headless',
    version: '0.1.0',
    summary: 'Runs the go-whatsapp-web-multidevice REST service with a persisted account session.',
    category: 'messaging',
    capabilities: ['compose', 'headless-browser', 'account-session', 'persistent-storage', 'network-listener'],
    ports: [{ name: 'REST API', port: 3003, protocol: 'http' }],
    secrets: [
      {
        key: 'WHATSAPP_WEBHOOK_SECRET',
        label: 'Webhook secret',
        required: false,
        description: 'Shared secret used when forwarding WhatsApp events into Xallet services.',
      },
    ],
    health: { url: 'http://localhost:3003/healthz' },
    hosts: {
      desktop: {
        enabled: true,
        driver: {
          kind: 'compose',
          composeFile: 'docker-compose.yml',
          services: ['whatsapp-bot'],
        },
      },
      'web-extension': {
        enabled: false,
        notes: 'WhatsApp Web sessions need browser automation and durable session storage outside WebContainer.',
        driver: {
          kind: 'remote-control',
          reason: 'Use the desktop host as the runner and control it from the extension.',
        },
      },
    },
  },
  {
    id: 'telegram-headless',
    name: 'Telegram Headless',
    version: '0.1.0',
    summary: 'Runs a local Telegram bot API/headless client suitable for bots and account automation.',
    category: 'messaging',
    capabilities: ['compose', 'account-session', 'persistent-storage', 'network-listener'],
    ports: [
      { name: 'Bot API', port: 3002, protocol: 'http' },
      { name: 'Stats', port: 8082, protocol: 'http' },
    ],
    secrets: [
      {
        key: 'TELEGRAM_BOT_TOKEN',
        label: 'Bot token',
        required: false,
      },
    ],
    health: { url: 'http://localhost:3002/healthz' },
    hosts: {
      desktop: {
        enabled: true,
        driver: {
          kind: 'compose',
          composeFile: 'docker-compose.yml',
          services: ['telegram-bot'],
        },
      },
      'web-extension': {
        enabled: false,
        notes: 'Full Telegram headless clients such as paul-nameless/tg should run in the desktop host or a remote runner.',
        driver: {
          kind: 'remote-control',
          reason: 'The extension can supervise or configure this workload, but should not own the long-lived native process.',
        },
      },
    },
  },
  {
    id: 'bot-builder',
    name: 'Bot Builder',
    version: '0.1.0',
    summary: 'A lightweight starter runtime for building bots directly inside Xallet.',
    category: 'bot',
    capabilities: ['webcontainer', 'nodepod', 'network-listener'],
    ports: [{ name: 'Preview', port: 3210, protocol: 'http' }],
    hosts: {
      desktop: {
        enabled: true,
        driver: {
          kind: 'process',
          command: 'npm',
          args: ['run', 'start'],
          cwd: 'workloads/bot-builder',
        },
      },
      'web-extension': {
        enabled: true,
        driver: {
          kind: 'webcontainer',
          files: botStarterFiles,
          startCommand: 'npm run start',
          previewPort: 3210,
        },
      },
    },
  },
  {
    id: 'figurate',
    name: 'Figurate Service',
    version: '0.1.0',
    summary: 'Hosts the Figurate service as a local workload managed by Xallet.',
    category: 'application',
    capabilities: ['compose', 'webcontainer', 'network-listener'],
    ports: [{ name: 'HTTP', port: 3220, protocol: 'http' }],
    health: { url: 'http://localhost:3220/healthz' },
    hosts: {
      desktop: {
        enabled: true,
        driver: {
          kind: 'compose',
          composeFile: 'docker-compose.yml',
          services: ['figurate'],
          profiles: ['figurate'],
        },
      },
      'web-extension': {
        enabled: true,
        notes: 'Runs as a browser-local Node service when it only needs WebContainer-supported APIs.',
        driver: {
          kind: 'webcontainer',
          files: figurateFiles,
          startCommand: 'npm run start',
          previewPort: 3220,
        },
      },
    },
  },
  {
    id: 'proof-of-presence',
    name: 'Proof of Presence',
    version: '0.1.0',
    summary: 'The current location, pin, radar, and collectible workload built on the Xallet runtime.',
    category: 'application',
    capabilities: ['compose', 'network-listener', 'persistent-storage'],
    ports: [
      { name: 'Portal API', port: 8080, protocol: 'http' },
      { name: 'Relay', port: 4000, protocol: 'ws' },
      { name: 'Frontend', port: 5173, protocol: 'http' },
    ],
    hosts: {
      desktop: {
        enabled: true,
        driver: {
          kind: 'compose',
          composeFile: 'docker-compose.yml',
          services: ['portal', 'relay', 'compass', 'radar', 'frontend', 'pgsql', 'redis'],
        },
      },
      'web-extension': {
        enabled: false,
        notes: 'This workload depends on Postgres, Redis, media storage, and native location APIs.',
        driver: {
          kind: 'remote-control',
          reason: 'Use the extension to control a desktop or remote Xallet runner.',
        },
      },
    },
  },
];

export function getXalletService(id: string) {
  return xalletServiceCatalog.find((service) => service.id === id);
}

export function listXalletServicesForHost(host: XalletHostKind) {
  return xalletServiceCatalog.filter((service) => service.hosts[host]?.enabled);
}

export function listUnsupportedXalletServicesForHost(host: XalletHostKind) {
  return xalletServiceCatalog.filter((service) => service.hosts[host] && !service.hosts[host]?.enabled);
}
