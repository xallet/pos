import type {
  XalletRegistryRunner,
  XalletRegistryServiceManifest,
  XalletRegistryTargetView,
} from './types';

/** Where a packaged host resolves service definitions from. */
export type XalletRegistrySourceKind = 'filesystem' | 'bundle' | 'remote';

export type XalletRegistrySourceConfig = {
  kind: XalletRegistrySourceKind;
  root?: string;
  url?: string;
  bundlePath?: string;
  cachePath?: string;
};

export type XalletRegistryBundle = {
  schema: 'xallet.registry.bundle.v1';
  source?: string;
  fetchedAt?: string;
  services: XalletRegistryServiceManifest[];
};

export type XalletRegistryCatalogResponse = XalletRegistryBundle;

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

const nodepodStarterFiles = {
  '/package.json': JSON.stringify(
    {
      name: 'xallet-nodepod-starter',
      type: 'module',
      scripts: {
        start: 'node /server.js',
      },
      dependencies: {},
    },
    null,
    2,
  ),
  '/server.js': [
    "import http from 'node:http';",
    '',
    'const port = Number(process.env.PORT || 3220);',
    'const server = http.createServer((req, res) => {',
    "  res.setHeader('content-type', 'application/json');",
    "  res.end(JSON.stringify({ service: 'nodepod-starter', ok: true, path: req.url }));",
    '});',
    '',
    "server.listen(port, () => console.log(`Nodepod starter listening on ${port}`));",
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
        package: 'browser-extension',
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
    capabilities: ['oci-container', 'headless-browser', 'account-session', 'persistent-storage', 'network-listener'],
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
        name: 'Managed OCI',
        driver: 'oci',
        implementation: 'xallet.io/oci-manager',
        image: 'aldinokemal2104/go-whatsapp-web-multidevice:latest',
        args: ['rest', '--basic-auth=admin:admin', '--port=3000', '--debug=true', '--os=Chrome', '--account-validation=false'],
        engine: {
          pin: 'docker',
          require: ['image.oci', 'network.tcp', 'volume.named'],
        },
        endpoints: {
          api: { target: 3000, published: 3003, protocol: 'http', visibility: 'host' },
        },
        volumes: [{ source: 'xallet-whatsapp-data', target: '/app/storages', type: 'named' }],
        command: 'desired state: running',
        message: 'Xallet directly manages the OCI container and its durable account-session volume.',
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
    id: 'whatsapp-account-linker',
    name: 'WhatsApp Account Linker',
    version: '0.1.0',
    publisher: 'xallet',
    category: 'account-linker',
    summary: 'One-shot local workload that links a WhatsApp account through the running Xallet WhatsApp adapter.',
    capabilities: ['account.link', 'whatsapp.account.link', 'local-process'],
    commands: ['request_pair_code'],
    restart: { mode: 'never' },
    secrets: [
      {
        key: 'WHATSAPP_HEADLESS_USER',
        label: 'WhatsApp adapter username',
        required: false,
      },
      {
        key: 'WHATSAPP_HEADLESS_PASSWORD',
        label: 'WhatsApp adapter password',
        required: false,
      },
    ],
    runners: {
      local: {
        name: 'Link WhatsApp Account',
        driver: 'process',
        implementation: 'xallet.io/process-runner',
        action: 'run',
        cwd: 'infra/workloads/whatsapp-account-linker',
        binary: 'python3',
        args: ['link_whatsapp.py'],
        command: 'python3 link_whatsapp.py',
        detached: false,
        timeoutSeconds: 30,
        message: 'Runs once on the local host and returns a WhatsApp pairing code; it does not replace the persistent WhatsApp headless adapter.',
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
    capabilities: ['oci-container', 'account-session', 'persistent-storage', 'network-listener'],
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
        name: 'Managed OCI',
        driver: 'oci',
        implementation: 'xallet.io/oci-manager',
        image: 'xallet/telegram-bot-api:local',
        build: { context: 'infra/image/telegram', file: 'Containerfile' },
        env: { TELEGRAM_LOCAL: 'true', TELEGRAM_STAT: 'true' },
        engine: {
          pin: 'docker',
          require: ['image.oci', 'network.tcp', 'volume.named'],
        },
        endpoints: {
          api: { target: 8081, published: 3002, protocol: 'http', visibility: 'host' },
          stats: { target: 8082, published: 8082, protocol: 'http', visibility: 'host' },
        },
        volumes: [{ source: 'xallet-telegram-data', target: '/var/lib/telegram-bot-api', type: 'named' }],
        command: 'desired state: running',
        message: 'Xallet builds and directly manages the Telegram OCI container.',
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
        implementation: 'xallet.io/process-runner',
        supported: false,
        cwd: 'infra/workloads/telegram-webhook-bot',
        binary: 'npm',
        args: ['run', 'dev'],
        command: 'npm run dev',
        message: 'Requires long-running process supervision; deploy targets are enabled first.',
      },
      cloudflare: {
        name: 'Cloudflare Worker',
        driver: 'deploy-command',
        implementation: 'xallet.io/cloudflare',
        action: 'deploy',
        provider: 'cloudflare',
        cwd: 'infra/workloads/telegram-webhook-bot',
        binary: 'npm',
        args: ['run', 'deploy:cloudflare'],
        command: 'npm run deploy:cloudflare',
        message: 'Deploys the Worker using the Cloudflare Wrangler CLI.',
      },
      vercel: {
        name: 'Vercel',
        driver: 'deploy-command',
        implementation: 'xallet.io/vercel',
        action: 'deploy',
        provider: 'vercel',
        cwd: 'infra/workloads/telegram-webhook-bot',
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
    id: 'node-sandbox-starter',
    name: 'Node Sandbox Starter',
    version: '0.1.0',
    publisher: 'xallet',
    category: 'bot',
    summary: 'A lightweight action-handler starter that runs an HTTP server inside the browser extension Nodepod runtime.',
    capabilities: ['nodepod', 'network-listener'],
    ports: [{ name: 'Preview', port: 3220, protocol: 'http' }],
    runners: {
      'web-extension': {
        name: 'Nodepod',
        driver: 'nodepod',
        entry: 'node /server.js',
        files: nodepodStarterFiles,
        message: 'Runs inside the browser extension Nodepod runtime.',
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
        implementation: 'xallet.io/process-runner',
        action: 'run',
        cwd: 'infra/workloads/local-script-runner',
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
    capabilities: ['oci-container', 'local-inference', 'model-pull', 'openai-compatible-api', 'ollama-api'],
    ports: [{ name: 'Ollama API', port: 11434, protocol: 'http' }],
    health: { url: 'http://localhost:11434/api/tags' },
    runners: {
      local: {
        name: 'Managed OCI',
        driver: 'oci',
        implementation: 'xallet.io/oci-manager',
        image: 'ollama/ollama:latest',
        args: ['serve'],
        env: { OLLAMA_HOST: '0.0.0.0' },
        engine: {
          pin: 'docker',
          require: ['image.oci', 'network.tcp', 'volume.named'],
        },
        endpoints: {
          api: { target: 11434, published: 11434, protocol: 'http', visibility: 'host' },
        },
        volumes: [{ source: 'xallet-ollama-data', target: '/root/.ollama', type: 'named' }],
        command: 'desired state: running',
        endpoint: {
          url: 'http://localhost:11434',
          protocol: 'ollama',
          openAICompatible: true,
        },
        message: 'Xallet directly manages the Ollama OCI container and model volume.',
      },
      'pull-llama32-3b': {
        name: 'Pull Llama 3.2 3B',
        driver: 'process',
        implementation: 'xallet.io/process-runner',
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
        implementation: 'xallet.io/process-runner',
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
        implementation: 'xallet.io/process-runner',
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
        implementation: 'xallet.io/process-runner',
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
        implementation: 'xallet.io/process-runner',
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
    return runner.package ?? 'browser-extension';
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
