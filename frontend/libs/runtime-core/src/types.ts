export type XalletHostKind = string;

export type XalletServiceCategory = string;

export type XalletCapability = string;

export type XalletSecret = {
  key: string;
  label: string;
  required: boolean;
  description?: string;
};

export type XalletPort = {
  name: string;
  port: number;
  protocol: 'http' | 'ws' | 'tcp';
};

export type DesktopDriver =
  | {
      kind: 'compose';
      composeFile: string;
      services: string[];
      profiles?: string[];
    }
  | {
      kind: 'process';
      command: string;
      args?: string[];
      cwd?: string;
    };

export type BrowserDriver =
  | {
      kind: 'extension-spoke';
      package: string;
      permissions: string[];
      commands: string[];
      uiPath?: string;
    }
  | {
      kind: 'webcontainer';
      files: Record<string, string>;
      installCommand?: string;
      startCommand: string;
      previewPort?: number;
    }
  | {
      kind: 'nodepod';
      entry: string;
      files: Record<string, string>;
    }
  | {
      kind: 'remote-control';
      reason: string;
    };

export type CloudDriver = {
  kind: 'deploy-command';
  command: string;
  cwd: string;
};

export type XalletHostTarget = {
  enabled: boolean;
  notes?: string;
  driver?: DesktopDriver | BrowserDriver | CloudDriver;
};

export type XalletServiceManifest = {
  id: string;
  name: string;
  version: string;
  summary: string;
  category: XalletServiceCategory;
  capabilities: XalletCapability[];
  secrets?: XalletSecret[];
  ports?: XalletPort[];
  health?: {
    url?: string;
    command?: string;
  };
  hosts: Partial<Record<XalletHostKind, XalletHostTarget>>;
};

export type XalletServiceStatus = 'stopped' | 'starting' | 'running' | 'failed' | 'unsupported';

export type XalletServiceRuntimeState = {
  serviceId: string;
  status: XalletServiceStatus;
  host: XalletHostKind;
  logs: string[];
  updatedAt: string;
};

export type XalletChannelEvent = {
  id: string;
  adapterId: string;
  provider: string;
  providerAccountId?: string;
  channelId?: string;
  channelName?: string;
  senderId?: string;
  senderName?: string;
  eventType: string;
  text?: string;
  payload?: Record<string, unknown>;
  receivedAt: string;
};

export type XalletChannelEventInput = Omit<XalletChannelEvent, 'id' | 'receivedAt'> & {
  id?: string;
  adapterId?: string;
  eventType?: string;
  receivedAt?: string;
};

export type XalletRegistryRunnerDriver = string;

export type XalletRegistryRunnerAction = 'run' | 'start' | 'stop' | 'pull' | 'install' | 'deploy' | 'check';

export type XalletRegistryRunner = {
  name?: string;
  driver: XalletRegistryRunnerDriver;
  supported?: boolean;
  message?: string;
  action?: XalletRegistryRunnerAction;
  command?: string;
  cwd?: string;
  binary?: string;
  args?: string[];
  detached?: boolean;
  timeoutSeconds?: number;
  env?: Record<string, string>;
  model?: {
    provider?: string;
    id?: string;
    source?: string;
    file?: string;
    format?: string;
    size?: string;
  };
  endpoint?: {
    url?: string;
    protocol?: string;
    openAICompatible?: boolean;
  };
  composeFile?: string;
  services?: string[];
  profiles?: string[];
  install?: {
    command?: string;
    binary?: string;
    args?: string[];
  };
  package?: string;
  permissions?: string[];
  commands?: string[];
  uiPath?: string;
  target?: string;
  files?: Record<string, string>;
  installCommand?: string;
  startCommand?: string;
  previewPort?: number;
  entry?: string;
};

export type XalletRegistryServiceManifest = {
  $schema?: string;
  id: string;
  name: string;
  version: string;
  publisher?: string;
  summary: string;
  category?: string;
  capabilities?: string[];
  commands?: string[];
  ports?: XalletPort[];
  health?: {
    url?: string;
    command?: string;
  };
  secrets?: XalletSecret[];
  runners: Record<string, XalletRegistryRunner>;
  dependsOn?: string[];
};

export type XalletRegistryTargetView = {
  id: string;
  name: string;
  driver: XalletRegistryRunnerDriver;
  supported: boolean;
  message: string;
  command: string;
  runner: XalletRegistryRunner;
};
