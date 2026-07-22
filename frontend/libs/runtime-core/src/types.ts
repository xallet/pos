export type XalletHostKind = string;

export type XalletServiceCategory = string;

export type XalletCapability = string;

export type XalletNodeRole = 'host' | 'link' | 'sync';

export type XalletNodePlacement = 'device' | 'remote';

export type XalletNodeTrustLevel = 'untrusted' | 'paired' | 'trusted';

export type XalletControlEventKind = string;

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
      kind: 'browser-hub';
      package: string;
      permissions: string[];
      commands: string[];
    }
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
  features?: string[];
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

export type XalletNodeRecord = {
  nodeId: string;
  entityId: string;
  role: XalletNodeRole;
  placement: XalletNodePlacement;
  platform: string;
  capabilities: string[];
  publicKey?: string;
  trustLevel: XalletNodeTrustLevel;
  lastSeen: string;
  syncCursor?: string;
  registeredAt: string;
  updatedAt: string;
};

export type XalletNodeRecordInput = Omit<
  XalletNodeRecord,
  'nodeId' | 'capabilities' | 'lastSeen' | 'registeredAt' | 'updatedAt'
> & {
  nodeId?: string;
  capabilities?: string[];
  trustLevel?: XalletNodeTrustLevel;
  lastSeen?: string;
  syncCursor?: string;
};

export type XalletLocalNodeIdentity = {
  nodeId: string;
  publicKey: string;
  createdAt: string;
};

export type XalletControlEvent = {
  id: string;
  entityId: string;
  nodeId?: string;
  sourceNodeId?: string;
  sourceEventId?: string;
  kind: XalletControlEventKind;
  payload?: Record<string, unknown>;
  occurredAt: string;
};

export type XalletSyncEventBatchInput = {
  sourceNodeId: string;
  events: XalletControlEvent[];
  cursor?: string;
};

export type XalletSyncEventBatchResult = {
  ingested: XalletControlEvent[];
  duplicates: string[];
  nextCursor?: string;
};

export type XalletNodeDiscovery = {
  service: string;
  host: XalletHostKind;
  version: string;
  roles: XalletNodeRole[];
  placements: XalletNodePlacement[];
  capabilities: string[];
  endpoints: Record<string, string>;
};

export type XalletPairingToken = {
  token: string;
  entityId: string;
  allowedRoles: XalletNodeRole[];
  createdAt: string;
  expiresAt: string;
  usedAt?: string;
  pairedNodeId?: string;
};

export type XalletPairingTokenInput = {
  entityId: string;
  allowedRoles?: XalletNodeRole[];
  ttlSeconds?: number;
};

export type XalletPairingClaimInput = {
  token: string;
  node: XalletNodeRecordInput;
  signature: string;
};

export type XalletPairingClaimResult = {
  node: XalletNodeRecord;
  discovery: XalletNodeDiscovery;
  syncCursor?: string;
};

export type XalletNearbySessionState = 'open' | 'connected' | 'closed' | 'expired';
export type XalletNearbyPeerState = 'pending' | 'approved' | 'rejected';
export type XalletNearbyFileState = 'ready' | 'receiving' | 'failed';

export type XalletNearbyLimits = {
  maxFileBytes: number;
  maxSessionBytes: number;
  maxTransfers: number;
  maxApprovedPeers: number;
};

export type XalletNearbySession = {
  id: string;
  advertiserNodeId: string;
  addresses: string[];
  state: XalletNearbySessionState;
  capabilities: string[];
  limits: XalletNearbyLimits;
  createdAt: string;
  expiresAt: string;
  connectedUntil?: string;
  code: string;
};

export type XalletNearbyPeer = {
  id: string;
  displayName: string;
  platform: string;
  publicKey?: string;
  state: XalletNearbyPeerState;
  joinedAt: string;
  lastActive: string;
};

export type XalletNearbyFile = {
  id: string;
  ownerPeerId?: string;
  name: string;
  size: number;
  mimeType: string;
  sha256?: string;
  state: XalletNearbyFileState;
  createdAt: string;
};

export type XalletNearbySnapshot = {
  session: XalletNearbySession;
  peers: XalletNearbyPeer[];
  files: XalletNearbyFile[];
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
  features?: string[];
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
