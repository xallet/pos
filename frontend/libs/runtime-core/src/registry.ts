import type {
  XalletRegistryRunner,
  XalletRegistryServiceManifest,
  XalletRegistryTargetView,
} from './types';

const botStarterFiles = {
  'package.json': JSON.stringify(
    {
      name: 'xallet-browser-bot-starter',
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
    "  res.end(JSON.stringify({ service: 'browser-bot-starter', ok: true, path: req.url }));",
    '});',
    '',
    "server.listen(port, () => console.log(`Browser route handler starter listening on ${port}`));",
  ].join('\n'),
};

export const xalletRegistryServices: XalletRegistryServiceManifest[] = [
  {
    $schema: '../schemas/xallet-service.schema.json',
    id: 'xallet.browser-use',
    name: 'Browser Use',
    version: '0.1.0',
    publisher: 'xallet',
    summary:
      'Browser capability adapter for Xallet routes that need tabs, page observation, DOM actions, extraction, or screenshots.',
    category: 'capability',
    capabilities: ['browser.tabs', 'browser.dom', 'browser.screenshot'],
    commands: ['open_url', 'get_active_tab', 'observe_page', 'click', 'type', 'extract_text', 'run_script', 'screenshot'],
    runners: {
      'web-extension': {
        driver: 'browser-hub',
        package: 'xallet-hub',
        permissions: ['tabs', 'activeTab', 'scripting'],
        commands: ['open_url', 'get_active_tab', 'observe_page', 'click', 'type', 'extract_text', 'run_script', 'screenshot'],
        message: 'Built into the browser hub because tabs, page context, scripting, and screenshots are default browser link-node capabilities.',
      },
      desktop: {
        driver: 'remote-control',
        target: 'web-extension',
        message: 'Desktop should control this through the paired browser hub link node.',
      },
      cloudflare: {
        driver: 'remote-control',
        target: 'browser-host',
        message: 'Cloud services should request this through a browser host.',
      },
    },
  },
  {
    $schema: '../schemas/xallet-service.schema.json',
    id: 'xallet.policy-index',
    name: 'Policy Index',
    version: '0.1.0',
    publisher: 'xallet',
    summary: 'Browser-local index of visited sites and their privacy, terms, and cookie policy pages.',
    category: 'privacy',
    capabilities: ['browser.history', 'browser.index'],
    features: ['policy.index', 'site.policy-discovery', 'privacy.policy-monitor'],
    commands: ['scan_active_tab', 'open_policy_page', 'export_index', 'clear_index'],
    runners: {
      'web-extension': {
        driver: 'extension-spoke',
        package: '@xallet/xallet-spoke-policy-index',
        permissions: ['storage', 'tabs', 'activeTab', 'scripting'],
        commands: ['scan_active_tab', 'open_policy_page', 'export_index', 'clear_index'],
        uiPath: 'entrypoints/policy-index-ui/index.html',
        message: "Runs locally in the browser so visited-site history stays on the user's device.",
      },
      safari: {
        driver: 'extension-spoke',
        package: '@xallet/xallet-spoke-policy-index',
        permissions: ['storage', 'tabs', 'activeTab', 'scripting'],
        commands: ['scan_active_tab', 'open_policy_page', 'export_index', 'clear_index'],
        uiPath: 'entrypoints/policy-index-ui/index.html',
        message: 'Package this WebExtension into a Safari app extension for macOS and iOS.',
      },
      desktop: {
        driver: 'remote-control',
        target: 'web-extension',
        message: 'Desktop should read this through the browser policy-index spoke.',
      },
    },
  },
  {
    $schema: '../schemas/xallet-service.schema.json',
    id: 'whatsapp-headless',
    name: 'WhatsApp Headless',
    version: '0.1.0',
    publisher: 'xallet',
    category: 'messaging',
    summary: 'Local WhatsApp account adapter with persisted session storage for routing messages and actions through Xallet.',
    capabilities: ['compose', 'headless-browser', 'account-session', 'persistent-storage', 'network-listener'],
    ports: [{ name: 'REST API', port: 3003, protocol: 'http' }],
    health: {
      url: 'http://localhost:3003/healthz',
    },
    secrets: [
      {
        key: 'WHATSAPP_WEBHOOK_SECRET',
        label: 'Webhook secret',
        required: false,
        description: 'Shared secret used when forwarding WhatsApp events into Xallet services.',
      },
    ],
    runners: {
      local: {
        name: 'Local Docker',
        driver: 'compose',
        composeFile: 'docker-compose.yml',
        services: ['whatsapp-bot'],
        command: 'docker compose up -d whatsapp-bot',
        message: 'Runs locally because WhatsApp routing needs durable browser/account session state.',
      },
      cloudflare: {
        name: 'Cloudflare Worker',
        driver: 'remote-control',
        supported: false,
        command: 'Not supported',
        message: 'WhatsApp headless needs native browser/session storage, not a serverless Worker runtime.',
      },
      vercel: {
        name: 'Vercel',
        driver: 'remote-control',
        supported: false,
        command: 'Not supported',
        message: 'WhatsApp headless needs native browser/session storage, not a serverless function runtime.',
      },
    },
  },
  {
    $schema: '../schemas/xallet-service.schema.json',
    id: 'telegram-headless',
    name: 'Telegram Headless',
    version: '0.1.0',
    publisher: 'xallet',
    category: 'messaging',
    summary: 'Local Telegram adapter for routing bot events and account automation through Xallet.',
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
    runners: {
      local: {
        name: 'Local Docker',
        driver: 'compose',
        composeFile: 'docker-compose.yml',
        services: ['telegram-bot'],
        command: 'docker compose up -d telegram-bot',
        message: 'Runs as a local Docker Compose service.',
      },
      cloudflare: {
        name: 'Cloudflare Worker',
        driver: 'remote-control',
        supported: false,
        command: 'Use Telegram Webhook Adapter instead',
        message: 'Telegram Bot API is a long-running native/container service; deploy webhook bots to Workers instead.',
      },
      vercel: {
        name: 'Vercel',
        driver: 'remote-control',
        supported: false,
        command: 'Use Telegram Webhook Adapter instead',
        message: 'Telegram Bot API is a long-running native/container service; deploy webhook bots to Vercel instead.',
      },
    },
  },
  {
    $schema: '../schemas/xallet-service.schema.json',
    id: 'telegram-webhook-bot',
    name: 'Telegram Webhook Adapter',
    version: '0.1.0',
    publisher: 'xallet',
    category: 'bot',
    summary: 'Portable Telegram webhook adapter for routing cloud events into Xallet services.',
    capabilities: ['cloudflare-worker', 'vercel', 'serverless', 'network-listener'],
    runners: {
      local: {
        name: 'Local Preview',
        driver: 'process',
        supported: false,
        cwd: 'workloads/telegram-webhook-bot',
        binary: 'npm',
        args: ['run', 'dev'],
        command: 'npm run dev',
        message: 'Requires long-running process supervision; deploy targets are enabled first.',
      },
      cloudflare: {
        name: 'Cloudflare Worker',
        driver: 'cloudflare-worker',
        cwd: 'workloads/telegram-webhook-bot',
        binary: 'npm',
        args: ['run', 'deploy:cloudflare'],
        command: 'npm run deploy:cloudflare',
        message: 'Deploys the Worker using the Cloudflare Wrangler CLI.',
      },
      vercel: {
        name: 'Vercel',
        driver: 'vercel',
        cwd: 'workloads/telegram-webhook-bot',
        binary: 'npm',
        args: ['run', 'deploy:vercel'],
        command: 'npm run deploy:vercel',
        message: 'Deploys the Vercel function project using the Vercel CLI.',
      },
    },
  },
  {
    $schema: '../schemas/xallet-service.schema.json',
    id: 'browser-bot-starter',
    name: 'Browser Route Handler Starter',
    version: '0.1.0',
    publisher: 'xallet',
    category: 'bot',
    summary: 'A lightweight action-handler starter that can run inside the browser extension WebContainer spoke.',
    capabilities: ['webcontainer', 'network-listener'],
    ports: [{ name: 'Preview', port: 3210, protocol: 'http' }],
    runners: {
      'web-extension': {
        name: 'WebContainer',
        driver: 'webcontainer',
        files: botStarterFiles,
        startCommand: 'npm run start',
        previewPort: 3210,
        message: 'Runs inside the browser extension WebContainer runtime.',
      },
    },
  },
  {
    $schema: '../schemas/xallet-service.schema.json',
    id: 'local-script-runner',
    name: 'Local Script Runner',
    version: '0.1.0',
    publisher: 'xallet',
    category: 'script-runner',
    summary: 'Runs local scripts as action handlers for desktop-side Xallet routes.',
    capabilities: ['local-process', 'script-runner'],
    runners: {
      local: {
        name: 'Run Script',
        driver: 'process',
        action: 'run',
        cwd: 'workloads/local-script-runner',
        binary: 'node',
        args: ['index.js'],
        command: 'node index.js',
        message: 'Executes a local action handler and returns its output to Xallet logs.',
      },
    },
  },
  {
    $schema: '../schemas/xallet-service.schema.json',
    id: 'ollama-local',
    name: 'Ollama Local Models',
    version: '0.1.0',
    publisher: 'xallet',
    category: 'model-runtime',
    summary: 'Runs Ollama as a local model capability for private profile-aware Xallet routes.',
    capabilities: ['local-inference', 'model-pull', 'openai-compatible-api', 'ollama-api'],
    ports: [{ name: 'Ollama API', port: 11434, protocol: 'http' }],
    health: { url: 'http://localhost:11434/api/tags' },
    runners: {
      local: {
        name: 'Start Ollama',
        driver: 'process',
        action: 'start',
        binary: 'ollama',
        args: ['serve'],
        detached: true,
        command: 'ollama serve',
        endpoint: {
          url: 'http://localhost:11434',
          protocol: 'ollama',
          openAICompatible: true,
        },
        message: 'Starts the local Ollama API as a detached desktop process.',
      },
      'pull-llama32-3b': {
        name: 'Pull Llama 3.2 3B',
        driver: 'process',
        action: 'pull',
        binary: 'ollama',
        args: ['pull', 'llama3.2:3b'],
        timeoutSeconds: 1800,
        command: 'ollama pull llama3.2:3b',
        model: {
          provider: 'ollama',
          id: 'llama3.2:3b',
          source: 'ollama-library',
          format: 'ollama',
        },
        message: 'Downloads a small general-purpose local chat model.',
      },
      'pull-nomic-embed': {
        name: 'Pull Nomic Embed',
        driver: 'process',
        action: 'pull',
        binary: 'ollama',
        args: ['pull', 'nomic-embed-text'],
        timeoutSeconds: 1800,
        command: 'ollama pull nomic-embed-text',
        model: {
          provider: 'ollama',
          id: 'nomic-embed-text',
          source: 'ollama-library',
          format: 'ollama',
        },
        message: 'Downloads a local embedding model for search, memory, and retrieval.',
      },
      'list-models': {
        name: 'List Models',
        driver: 'process',
        action: 'check',
        binary: 'ollama',
        args: ['list'],
        command: 'ollama list',
        message: 'Lists models already available on this desktop.',
      },
    },
  },
  {
    $schema: '../schemas/xallet-service.schema.json',
    id: 'llama-cpp-local',
    name: 'llama.cpp Local Server',
    version: '0.1.0',
    publisher: 'xallet',
    category: 'model-runtime',
    summary: "Runs a local GGUF model capability through llama.cpp's OpenAI-compatible HTTP server.",
    capabilities: ['local-inference', 'gguf', 'openai-compatible-api'],
    ports: [{ name: 'OpenAI-compatible API', port: 8088, protocol: 'http' }],
    health: { url: 'http://localhost:8088/health' },
    runners: {
      local: {
        name: 'Start GGUF Server',
        driver: 'process',
        action: 'start',
        binary: 'llama-server',
        args: ['-m', 'models/llama.cpp/model.gguf', '--host', '127.0.0.1', '--port', '8088'],
        detached: true,
        command: 'llama-server -m models/llama.cpp/model.gguf --host 127.0.0.1 --port 8088',
        endpoint: {
          url: 'http://localhost:8088/v1',
          protocol: 'openai',
          openAICompatible: true,
        },
        model: {
          provider: 'llama.cpp',
          id: 'local-gguf',
          source: 'models/llama.cpp/model.gguf',
          file: 'models/llama.cpp/model.gguf',
          format: 'gguf',
        },
        message: "Requires llama.cpp's llama-server binary and a GGUF model at models/llama.cpp/model.gguf.",
      },
      'check-binary': {
        name: 'Check llama-server',
        driver: 'process',
        action: 'check',
        binary: 'llama-server',
        args: ['--version'],
        command: 'llama-server --version',
        message: "Checks whether llama.cpp's server binary is available on PATH.",
      },
    },
  },
];

export function listRegistryServices() {
  return xalletRegistryServices;
}

export function getRegistryService(id: string) {
  return xalletRegistryServices.find((service) => service.id === id);
}

export function listRegistryServicesForRunner(runnerId: string) {
  return xalletRegistryServices.filter((service) => Boolean(service.runners[runnerId]));
}

export function listRunnableRegistryServicesForBrowser() {
  return xalletRegistryServices.filter((service) =>
    Object.values(service.runners).some((runner) => isBrowserRunnableRunner(runner)),
  );
}

export function listRegistryTargetsForBrowser(service: XalletRegistryServiceManifest): XalletRegistryTargetView[] {
  return Object.entries(service.runners)
    .filter(([, runner]) => isBrowserVisibleRunner(runner))
    .map(([id, runner]) => toRegistryTargetView(id, runner));
}

export function isBrowserRunnableRunner(runner: XalletRegistryRunner) {
  if (runner.supported === false) {
    return false;
  }
  return (
    runner.driver === 'browser-hub' ||
    runner.driver === 'extension-spoke' ||
    runner.driver === 'webcontainer' ||
    runner.driver === 'nodepod'
  );
}

export function isBrowserVisibleRunner(runner: XalletRegistryRunner) {
  return isBrowserRunnableRunner(runner) || runner.driver === 'remote-control';
}

export function toRegistryTargetView(id: string, runner: XalletRegistryRunner): XalletRegistryTargetView {
  return {
    id,
    name: runner.name ?? titleCase(id),
    driver: runner.driver,
    supported: runner.supported ?? isBrowserRunnableRunner(runner),
    message: runner.message ?? defaultMessageForRunner(runner),
    command: runner.command ?? commandForRunner(runner),
    runner,
  };
}

function commandForRunner(runner: XalletRegistryRunner) {
  if (runner.command) {
    return runner.command;
  }
  if (runner.binary) {
    return [runner.binary, ...(runner.args ?? [])].join(' ');
  }
  if (runner.driver === 'webcontainer') {
    return runner.startCommand ?? 'start webcontainer';
  }
  if (runner.driver === 'extension-spoke') {
    return runner.package ?? 'extension spoke';
  }
  if (runner.driver === 'browser-hub') {
    return runner.package ?? 'xallet-hub';
  }
  return runner.driver;
}

function defaultMessageForRunner(runner: XalletRegistryRunner) {
  if (isBrowserRunnableRunner(runner)) {
    return 'Runnable by the browser extension host.';
  }
  return 'Visible in the extension, executed by another Xallet host.';
}

function titleCase(value: string) {
  return value
    .replaceAll('-', ' ')
    .split(' ')
    .filter(Boolean)
    .map((word) => word.charAt(0).toUpperCase() + word.slice(1))
    .join(' ');
}
