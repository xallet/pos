export type XalletHostKind = 'desktop' | 'web-extension' | 'mobile';

export type XalletServiceCategory =
  | 'messaging'
  | 'bot'
  | 'ai'
  | 'database'
  | 'application'
  | 'utility';

export type XalletCapability =
  | 'compose'
  | 'local-process'
  | 'webcontainer'
  | 'nodepod'
  | 'headless-browser'
  | 'persistent-storage'
  | 'network-listener'
  | 'account-session'
  | 'remote-control';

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

export type XalletHostTarget = {
  enabled: boolean;
  notes?: string;
  driver?: DesktopDriver | BrowserDriver;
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
