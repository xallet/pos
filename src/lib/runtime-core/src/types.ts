export type XalletHostKind = string;

export type XalletServiceCategory = string;

export type XalletCapability = string;

export type XalletNodeKind = 'host' | 'guest';
export type XalletPeerRole = 'main' | 'sync' | 'link';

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
  protocol: 'http' | 'ws' | 'tcp' | 'udp';
};

export type XalletHypervisor = 'vz' | 'qemu' | 'lima' | 'utm' | 'deploy-command';

export type XalletGuestHealth = {
  kind?: 'none' | 'ssh' | 'qemu-agent' | 'tcp';
  port?: number;
  intervalSeconds?: number;
  timeoutSeconds?: number;
  retries?: number;
  startupSeconds?: number;
};

export type XalletVMSnapshot = {
  enabled?: boolean;
  retention?: number;
};

export type DesktopDriver =
  | {
      kind: 'oci';
      image: string;
      platform?: string;
      build?: XalletImageBuild;
      command?: string[];
      environment?: Record<string, string>;
      engine?: XalletEnginePlacement;
      endpoints?: Record<string, XalletEndpoint>;
      volumes?: XalletVolume[];
      secrets?: Record<string, XalletSecretReference>;
      networks?: string[];
      resources?: XalletResources;
      devices?: XalletDevice[];
      containerHealth?: XalletContainerHealth;
      user?: string;
      workingDir?: string;
      readOnly?: boolean;
      replicas?: number;
    }
  | {
      kind: 'process';
      command: string;
      args?: string[];
      cwd?: string;
      action?: string;
      environment?: Record<string, string>;
      detached?: boolean;
      timeoutSeconds?: number;
    }
  | {
      /** Provisioning recipe handled by the Package Installer Organizer. */
      kind: 'package-install';
      implementation: string;
      manager?: string;
      /** Builder capability to resolve when package is provider-specific. */
      capability?: string;
      package?: string;
      binary?: string;
      binaries?: string[];
    }
  | {
      kind: 'virtual-machine';
      image: string;
      hypervisor: XalletHypervisor;
      disk?: string;
      graphics?: 'headless' | 'vnc' | 'virtio';
      environment?: Record<string, string>;
      resources?: XalletResources;
      endpoints?: Record<string, XalletEndpoint>;
      volumes?: XalletVolume[];
      secrets?: Record<string, XalletSecretReference>;
      guestHealth?: XalletGuestHealth;
      snapshot?: XalletVMSnapshot;
      replicas?: number;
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
  provider?: string;
  component?: string;
  project?: string;
  command: string;
  cwd: string;
  removeCommand?: string;
  removeArgs?: string[];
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
  restart?: XalletRestartPolicy;
  hosts: Partial<Record<XalletHostKind, XalletHostTarget>>;
};

export type XalletRestartPolicy = {
  mode?: 'never' | 'on-failure' | 'always';
  maxAttempts?: number;
  baseDelaySeconds?: number;
  maxDelaySeconds?: number;
  unhealthyThreshold?: number;
};

export type XalletHealthStatus =
  | 'unknown'
  | 'starting'
  | 'healthy'
  | 'unhealthy'
  | 'not-configured';

export type XalletServiceStatus =
  | 'stopped'
  | 'starting'
  | 'running'
  | 'stopping'
  | 'failed'
  | 'unsupported';

export type XalletServiceRuntimeState = {
  serviceId: string;
  loadId?: string;
  desiredStatus?: XalletServiceStatus;
  status: XalletServiceStatus;
  host: XalletHostKind;
  logs: string[];
  health?: {
    status: XalletHealthStatus;
    message?: string;
    checkedAt?: string;
    consecutiveSuccesses: number;
    consecutiveFailures: number;
  };
  reconcile?: {
    restartAttempts: number;
    nextRestartAt?: string;
    lastObservedAt?: string;
  };
  updatedAt: string;
};

export type XalletChannelEvent = {
  id: string;
  contentId?: string;
  payloadCid?: string;
  adapterId: string;
  provider: string;
  providerAccountId?: string;
  providerEventId?: string;
  upstreamKey?: string;
  identity?: Record<string, unknown>;
  sourceNodeId?: string;
  accountBindingId?: string;
  channelId?: string;
  channelName?: string;
  senderId?: string;
  senderName?: string;
  eventType: string;
  text?: string;
  payload?: Record<string, unknown>;
  occurredAt?: string;
  receivedAt: string;
};

export type XalletChannelEventInput = Omit<XalletChannelEvent, 'id' | 'receivedAt'> & {
  id?: string;
  adapterId?: string;
  eventType?: string;
  receivedAt?: string;
};

export type XalletEntity = {
  id: string;
  displayName: string;
  coordinatorNodeId?: string;
  status: 'active';
  createdAt: string;
  updatedAt: string;
};

export type XalletProfile = {
  id: string; entityId: string; displayName: string; status: string;
  createdAt: string; updatedAt: string;
};

export type XalletProfileIdentity = {
  id: string; entityId: string; kind: 'person' | 'recovery' | 'delegate';
  label: string; status: string; createdAt: string; updatedAt: string;
};

export type XalletProfileSetup = {
  entity: XalletEntity; profile: XalletProfile; identity: XalletProfileIdentity;
  membership: { profileId: string; identityId: string; role: 'owner' | 'manager'; createdAt: string };
  security: { seedConfigured: boolean; recoveryKitAvailable: boolean; seedFormat?: string; entityFingerprint?: string; legacyRecoveryAvailable?: boolean; updatedAt?: string };
  recoverySeed?: XalletEntityRecoverySeed;
  recoveryDescriptor?: XalletEntityRecoveryDescriptor;
  recoveryBundle?: XalletEntityRecoveryBundle;
  computerRegistration?: { status?: 'ready' | 'deferred'; computerId?: string; message?: string };
};

export type XalletProfileSetupInput = {
  profile: { id?: string; displayName: string };
  identity: { id?: string; kind?: 'person' | 'recovery' | 'delegate'; label?: string };
  security?: { recoveryPhrase?: string; recoveryPassphrase?: string };
};

export type XalletEntityRecoverySeed = {
  schema: 'xallet.seed.v1'; phrase: string; wordCount: 24; fingerprint: string;
};

export type XalletEntityRecoveryDescriptor = {
  schema: 'xallet.seed.v1'; entityId: string; profileId: string; identityId: string;
  seedFormat: string; derivation: string; entityPublicKey: string; ownerPublicKey: string;
  fingerprint: string; coordinator?: XalletEntityPeerAuthorityBinding; createdAt: string;
};

export type XalletEntityPeerAuthorityBinding = {
  schema: 'xallet.entity-peer-authority.v1'; entityId: string; peerId: string;
  peerRole: 'main'; publicKey: string; issuedAt: string; signature: string;
};

export type XalletEntityRecoveryBundle = {
  schema: 'xallet.entity.recovery.v1'; entityId: string; createdAt: string;
  kdf: { algorithm: 'pbkdf2-sha256'; iterations: number; salt: string };
  cipher: { algorithm: 'aes-256-gcm'; nonce: string; ciphertext: string };
};

export type XalletIdentityPasskey = {
  id: string; identityId: string; label: string; createdAt: string; lastUsedAt?: string;
};

export type XalletAccountLinkStatus = 'pending' | 'active' | 'disabled';
export type XalletAccountBindingStatus = 'online' | 'offline' | 'degraded' | 'disabled';
export type XalletApprovalPolicy = 'automatic' | 'every-time';
export type XalletDeliveryStatus =
  | 'pending_approval' | 'queued' | 'waiting_target' | 'delivering'
  | 'retry_wait' | 'delivered' | 'failed' | 'rejected';

export type XalletAccountLink = {
  id: string; entityId: string; adapterId: string; provider: string;
  providerAccountId: string; label: string; status: XalletAccountLinkStatus;
  metadata?: Record<string, unknown>; createdAt: string; updatedAt: string;
};

export type XalletAccountBinding = {
  id: string; entityId: string; accountLinkId: string; nodeId: string; adapterId: string;
  providerAccountId: string; sessionRef: string;
  capabilities: string[]; status: XalletAccountBindingStatus; priority: number;
  metadata?: Record<string, unknown>; lastSeen: string; createdAt: string; updatedAt: string;
};

export type XalletNodeEndpoint = {
  id: string; nodeId: string; capability: string; url: string; enabled: boolean;
  lastStatusCode?: number; lastError?: string; lastAttemptAt?: string;
  createdAt: string; updatedAt: string;
};

export type XalletGrant = {
  id: string; entityId: string; name: string; accountLinkId: string;
  eventTypes: string[]; allowedFields: string[]; approval: XalletApprovalPolicy;
  enabled: boolean; createdAt: string; updatedAt: string;
};

export type XalletRoute = {
  id: string; entityId: string; name: string; accountLinkId: string;
  eventType?: string; grantId: string; targetCapability: string;
  targetPlacement?: XalletNodePlacement; preferredNodeId?: string;
  enabled: boolean; createdAt: string; updatedAt: string;
};

export type XalletDelivery = {
  id: string; entityId: string; eventId: string; contentId: string; routeId: string; grantId: string;
  targetCapability: string; selectedNodeId?: string; endpointId?: string;
  status: XalletDeliveryStatus; envelope: Record<string, unknown>; idempotencyKey: string;
  attemptCount: number; nextAttemptAt?: string; lastStatusCode?: number; lastError?: string;
  approvedAt?: string; rejectedAt?: string; deliveredAt?: string;
  createdAt: string; updatedAt: string;
};

export type XalletAuditEntry = {
  id: string; entityId: string; kind: string; resourceId?: string;
  details?: Record<string, unknown>; occurredAt: string;
};

export type XalletQuarantinedEvent = {
  event: XalletChannelEvent; reason: string; createdAt: string; resolvedAt?: string;
};

export type XalletCanonicalEvent = {
  contentId: string; entityId: string; accountLinkId: string;
  identity: Record<string, unknown>; event: XalletChannelEvent;
  identityStrength: 'upstream' | 'semantic' | 'adapter' | 'derived' | 'observation';
  firstObservedAt: string;
};

export type XalletEventObservation = {
  id: string; contentId: string; bindingId?: string; nodeId?: string;
  adapterId: string; providerEventId?: string; payloadCid: string;
  event: XalletChannelEvent; observedAt: string;
};

export type XalletReplicationEvent = {
  id: string; cursor: number; originNodeId: string; entityId: string;
  kind: string; resourceId: string; body: unknown; occurredAt: string;
};

export type XalletReplicationPeerState = {
  nodeId: string; pullCursor: number; pushCursor: number; lastError?: string; lastSyncAt?: string;
};

export type XalletNodeRecord = {
  nodeId: string;
  entityId: string;
  nodeKind?: XalletNodeKind;
  peerRole?: XalletPeerRole;
  parentNodeId?: string;
  placement: XalletNodePlacement;
  platform: string;
  trustLevel: XalletNodeTrustLevel;
  lastSeen: string;
  registeredAt: string;
  updatedAt: string;
  peers: XalletNodePeer[];
};

export type XalletNodePeer = {
  peerId: string;
  peerRole: XalletPeerRole;
  platform?: string;
  capabilities: string[];
  publicKey?: string;
  trustLevel: XalletNodeTrustLevel;
  lastSeen: string;
  syncCursor?: string;
  registeredAt: string;
  updatedAt: string;
};

// Peer registration is an internal control-plane operation. Product clients
// read normalized device and Computer relationships through /v1/connections.
export type XalletNodeRecordInput = {
  nodeId?: string;
  entityId: string;
  nodeKind?: XalletNodeKind;
  peerRole?: XalletPeerRole;
  parentNodeId?: string;
  placement: XalletNodePlacement;
  platform: string;
  capabilities?: string[];
  trustLevel?: XalletNodeTrustLevel;
  publicKey?: string;
  lastSeen?: string;
  syncCursor?: string;
};

export type XalletLocalNodeIdentity = {
  nodeId: string;
  publicKey: string;
  createdAt: string;
  algorithm?: 'Ed25519';
  storage?: 'keychain' | 'android-keystore';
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

export type XalletSyncEventPage = {
  events: XalletControlEvent[];
  nextCursor?: string;
};

export type XalletHostHealth = {
  ok: boolean;
  service: string;
  host: XalletHostKind;
};

export type XalletNodeDiscovery = {
  service: string;
  host: XalletHostKind;
  version: string;
  nodeKinds?: XalletNodeKind[];
  peerRoles?: XalletPeerRole[];
  placements: XalletNodePlacement[];
  capabilities: string[];
  endpoints: Record<string, string>;
};

export type XalletPairingToken = {
  token: string;
  entityId: string;
  allowedPeerRoles: XalletPeerRole[];
  gatewayNodeId?: string;
  createdAt: string;
  expiresAt: string;
  usedAt?: string;
  pairedNodeId?: string;
};

export type XalletPairingTokenInput = {
  entityId: string;
  allowedPeerRoles?: XalletPeerRole[];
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

export const XALLET_LINK_PROTOCOL_VERSION = 1 as const;

export type XalletLinkProtocolVersion = typeof XALLET_LINK_PROTOCOL_VERSION;

export type XalletLinkEnvelopeKind = 'command' | 'event' | 'snapshot' | 'acknowledgement';

export type XalletLinkEnvelope = {
  protocolVersion: XalletLinkProtocolVersion;
  id: string;
  kind: XalletLinkEnvelopeKind;
  sourceNodeId: string;
  targetNodeId?: string;
  capability: string;
  correlationId?: string;
  idempotencyKey?: string;
  createdAt: string;
  payload: Record<string, unknown>;
};

export type XalletLinkEngineState = 'stopped' | 'starting' | 'running' | 'failed';

export type XalletLinkEngineConfiguration = {
  protocolVersion: XalletLinkProtocolVersion;
  requestedNodeId?: string;
  entityId?: string;
};

export type XalletLinkEngineSnapshot = {
  protocolVersion: XalletLinkProtocolVersion;
  nodeId: string;
  peerRole: 'link';
  platform: 'ios' | 'android';
  state: XalletLinkEngineState;
  capabilities: string[];
  updatedAt: string;
  lastError?: string;
};

export type XalletLinkEngineEventKind =
  | 'engine.started'
  | 'engine.stopped'
  | 'engine.failed'
  | 'app.foregrounded'
  | 'app.backgrounded';

export type XalletLinkEngineEvent = {
  sequence: number;
  kind: XalletLinkEngineEventKind;
  snapshot: XalletLinkEngineSnapshot;
};

export type XalletCapabilityEvent = {
  protocolVersion: XalletLinkProtocolVersion;
  id: string;
  idempotencyKey: string;
  capability: string;
  kind: string;
  source: string;
  createdAt: string;
  receivedAt: string;
  payload: Record<string, unknown>;
};

export type XalletLinkPairing = {
  hostUrl: string;
  nodeId: string;
  entityId: string;
  publicKey: string;
  pairedAt: string;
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
  discovery: 'manual' | 'mdns';
  capabilities: string[];
  limits: XalletNearbyLimits;
  createdAt: string;
  expiresAt: string;
  connectedUntil?: string;
  code: string;
};

// A LAN discovery observation is not a joined, trusted, or approved peer.
// Its endpoint deliberately excludes the QR/manual URL fragment secret.
export type XalletNearbyCandidate = {
  id: string;
  advertiserNodeId: string;
  endpoint: string;
  code: string;
  capabilities: string[];
  state: 'candidate';
  observedAt: string;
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
  session?: XalletNearbySession;
  peers: XalletNearbyPeer[];
  files: XalletNearbyFile[];
  candidates: XalletNearbyCandidate[];
};

export type XalletRegistryRunnerDriver = string;

export type XalletPluginReference = {
  source: string;
  version?: string;
  capability?: string;
};

// Pocket YAML uses this resource envelope. It makes authoring portable and
// versioned while the API continues to expose the generated Pocket UUID in
// runtime views.
export type XalletPocketDocument = {
  apiVersion: 'xallet.io/v1alpha1';
  kind: 'Pocket';
  metadata: XalletPocketMetadata;
  spec: XalletPocketSpec;
};

export type XalletPocketMetadata = {
  // Omit on creation. Xallet generates the Pocket UUID and accepts it only
  // when updating that exact resource by URL.
  id?: string;
  name: string;
};

export type XalletPocketSpec = {
  composition?: XalletPocketComposition;
  items?: XalletPocketItemInput[];
};

export type XalletPocketComposition = {
  mode?: 'strict' | 'loose';
  domain?: string;
  // Distributed intent keeps Computer selection in the control plane; YAML
  // still never names a live Computer or engine socket.
  placement?: { strategy?: 'prefer-local' | 'distributed' };
  networks?: Record<string, XalletPocketNetwork>;
  volumes?: Record<string, XalletPocketLogicalVolume>;
};

export type XalletPocketNetwork = {
  driver?: string;
  internal?: boolean;
  scope?: 'engine-local' | 'xallet';
  labels?: Record<string, string>;
};

export type XalletPocketLogicalVolume = {
  driver?: string;
  scope?: string;
  access?: string;
  lifecycle?: string;
};

export type XalletPocketItemInput = {
  id?: string;
  kind: 'network' | 'storage' | 'display' | 'worker' | 'container' | 'virtualizer' | 'organizer';
  name?: string;
  source?: string;
  runner?: string;
  provider?: string;
  component?: string;
  plugin?: XalletPluginReference;
  organizer?: string;
  project?: string;
  cwd?: string;
  approval?: 'required' | 'automatic';
  replicas?: number;
  desiredStatus?: 'running' | 'stopped';
  configuration?: Record<string, unknown>;
  image?: string;
  platform?: string;
  command?: string[];
  environment?: Record<string, string>;
  dependsOn?: Record<string, { condition?: 'service_started' | 'service_healthy' }>;
  networks?: string[];
  engine?: XalletEnginePlacement;
  endpoints?: Record<string, XalletEndpoint>;
};

export type XalletPocketOrganizerState = {
  status?: 'stopped' | 'starting' | 'running' | 'failed' | 'unsupported' | 'approval-required';
  message?: string;
  nativeId?: string;
  endpoint?: string;
  fingerprint?: string;
  approvalId?: string;
  approvalAction?: 'apply' | 'remove';
  approvalStatus?: 'pending' | 'approved' | 'rejected';
  observation?: {
    resourceCount?: number;
    desiredCount?: number;
    readyCount?: number;
    nativeIds?: string[];
  };
  observedAt?: string;
  updatedAt?: string;
};

export type XalletPluginArtifact = {
  os?: string;
  arch?: string;
  url?: string;
  sha256?: string;
  executable?: string;
};

export type XalletPackageRole = 'organizer' | 'manager' | 'builder' | 'worker';

export type XalletAuthorizationDecision = 'approved' | 'not_required' | 'pending' | 'denied';

export type XalletAuthorizationContext = {
  protocol: 'xallet.authorization.v1';
  decision: XalletAuthorizationDecision;
  action: string;
  capability: string;
  packageId: string;
  nodeId?: string;
  targetNodeId?: string;
  workerId?: string;
  containerId?: string;
  pocketId?: string;
  itemId?: string;
  grantId?: string;
  approvalId?: string;
  capabilityContext?: string[];
  reason?: string;
  expiresAt?: string;
};

export type XalletWorkerHandoffMode = 'restart' | 'checkpoint';

export type XalletWorkerHandoffStage =
  | 'requested'
  | 'prepared'
  | 'source-stopped'
  | 'target-started'
  | 'committed'
  | 'cancelled'
  | 'failed';

export type XalletWorkerCheckpoint = {
  protocol: 'xallet.worker.checkpoint.v1';
  version: string;
  workerId: string;
  packageId: string;
  contentType: 'application/json';
  digest: string;
  data: unknown;
};

export type XalletWorkerHandoffRequest = {
  protocol: 'xallet.worker.handoff.v1';
  requestId: string;
  idempotencyKey: string;
  sourceLoadId?: string;
  workerId: string;
  packageId: string;
  sourceNodeId: string;
  targetNodeId: string;
  containerId?: string;
  pocketId?: string;
  itemId?: string;
  mode: XalletWorkerHandoffMode;
  desiredStatus: 'running';
  stateful?: boolean;
  capabilityContext?: string[];
  authorization?: XalletAuthorizationContext;
  checkpoint?: XalletWorkerCheckpoint;
  deadline?: string;
};

export type XalletWorkerHandoffPlan = {
  requestId: string;
  workerId: string;
  packageId: string;
  sourceNodeId: string;
  targetNodeId: string;
  mode: XalletWorkerHandoffMode;
  decision: 'allowed' | 'blocked';
  requiresApproval?: boolean;
  reason: string;
};

export type XalletWorkerHandoffRecord = {
  id: string;
  protocol: 'xallet.worker.handoff.v1';
  requestId: string;
  idempotencyKey: string;
  workerId: string;
  packageId: string;
  sourceNodeId: string;
  targetNodeId: string;
  pocketId?: string;
  itemId?: string;
  approvalId?: string;
  mode: XalletWorkerHandoffMode;
  stage: XalletWorkerHandoffStage;
  targetLoadId?: string;
  checkpoint?: XalletWorkerCheckpoint;
  reason?: string;
  retryable?: boolean;
  createdAt: string;
  updatedAt: string;
};

export type XalletPackageRequirement = {
  packageId?: string;
  version?: string;
  capability?: string;
  role?: XalletPackageRole;
};

export type XalletPackageRelationshipKind =
  | 'provides'
  | 'requires'
  | 'hosts'
  | 'creates'
  | 'contains'
  | 'observes'
  | 'uses';

export type XalletPackageRelationship = {
  kind: XalletPackageRelationshipKind;
  target: string;
};

export type XalletPluginManifest = {
  id: string;
  name?: string;
  version: string;
  protocol: 'xallet.plugin.v1';
  provider?: string;
  roles: XalletPackageRole[];
  kinds: string[];
  capabilities: string[];
  provides?: string[];
  requires?: XalletPackageRequirement[];
  relationships?: XalletPackageRelationship[];
  /** Reusable implementation selected by this declarative Package. */
  driver?: string;
  /** Non-secret, driver-specific declarative configuration. */
  config?: Record<string, unknown>;
  transport?: 'stdio' | 'ipc';
  platforms?: string[];
  executable?: string;
  artifacts?: XalletPluginArtifact[];
	permissions?: string[];
};

export type XalletRegistryRunnerAction = 'run' | 'start' | 'stop' | 'pull' | 'install' | 'deploy' | 'check';

export type XalletRegistryRunner = {
  name?: string;
  driver: XalletRegistryRunnerDriver;
  /** Reusable Package selected to execute this provider-neutral runner shape. */
  implementation?: string;
  /** Optional compatible version or range for the implementation Package. */
  implementationVersion?: string;
  supported?: boolean;
  message?: string;
  action?: XalletRegistryRunnerAction;
  provider?: string;
  component?: string;
  project?: string;
  command?: string;
  removeCommand?: string;
  removeArgs?: string[];
  cwd?: string;
  binary?: string;
  binaries?: string[];
  args?: string[];
  detached?: boolean;
  timeoutSeconds?: number;
  env?: Record<string, string>;
  /** Optional native package-manager route for package-install runners. */
  manager?: string;
  /** Optional provider-neutral Builder capability for package-install runners. */
  capability?: string;
  package?: string;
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
  image?: string;
  platform?: string;
  build?: XalletImageBuild;
  engine?: XalletEnginePlacement;
  hypervisor?: XalletHypervisor;
  disk?: string;
  graphics?: 'headless' | 'vnc' | 'virtio';
  guestHealth?: XalletGuestHealth;
  snapshot?: XalletVMSnapshot;
  endpoints?: Record<string, XalletEndpoint>;
  volumes?: XalletVolume[];
  secrets?: Record<string, XalletSecretReference>;
  networks?: string[];
  resources?: XalletResources;
  devices?: XalletDevice[];
  containerHealth?: XalletContainerHealth;
  user?: string;
  workingDir?: string;
  readOnly?: boolean;
  replicas?: number;
  install?: {
    command?: string;
    binary?: string;
    args?: string[];
  };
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

export type XalletImageBuild = {
  context: string;
  file?: string;
};

export type XalletEngineId =
  | 'docker'
  | 'podman'
  | 'apple-container'
  | (string & {});

export type XalletEnginePlacement = {
  pin?: XalletEngineId;
  prefer?: XalletEngineId[];
  avoid?: XalletEngineId[];
  require?: string[];
};

export type XalletEndpoint = {
  capability?: string;
  target: number;
  published?: number;
  protocol: 'http' | 'ws' | 'tcp' | 'udp';
  visibility?: 'private' | 'application' | 'host' | 'entity';
};

export type XalletVolume = {
  source: string;
  target: string;
  type?: 'named' | 'bind';
  readOnly?: boolean;
  lifecycle?: 'retain' | 'application';
};

export type XalletSecretReference = {
  environment?: string;
  file?: string;
  required?: boolean;
};

export type XalletResources = {
  cpus?: string;
  memory?: string;
  pidsLimit?: number;
  gpus?: string[];
};

export type XalletDevice = {
  source: string;
  target?: string;
  permissions?: string;
};

export type XalletContainerHealth = {
  command: string[];
  intervalSeconds?: number;
  timeoutSeconds?: number;
  retries?: number;
  startPeriodSeconds?: number;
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
  restart?: XalletRestartPolicy;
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

export type XalletItemHealthStatus =
  | 'unknown'
  | 'starting'
  | 'degraded'
  | 'healthy'
  | 'failed';

export type XalletItemDependencyView = {
  itemId: string;
  condition?: 'service_started' | 'service_healthy';
};

export type XalletLoadView = {
  id: string;
  replica: number;
  engineId: string;
  status: 'created' | 'running' | 'stopped' | 'failed';
  health?: string;
  healthy: boolean;
  lastError?: string;
  observedAt?: string;
};

export type XalletItemHealthView = {
  pocketId: string;
  itemId: string;
  status: XalletItemHealthStatus;
  desired: number;
  running: number;
  ready: number;
  failed: number;
  stopped: number;
  order: number;
  dependsOn?: XalletItemDependencyView[];
  message?: string;
  loads: XalletLoadView[];
  observedAt?: string;
};

export type XalletPocketItemsResponse = {
  pocketId: string;
  items: XalletItemHealthView[];
};
