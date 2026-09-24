// Public shapes for xallet-api-v1. The canonical endpoint contract is served
// by xalletd at /v1/openapi.json; these types are the lightweight client view.

export type XalletV1OperationStatus =
  | 'accepted'
  | 'running'
  | 'completed'
  | 'blocked'
  | 'requires_approval'
  | 'failed'
  | 'cancelled';

export type XalletV1Resource<T> = { data: T };
export type XalletV1Collection<T> = { data: T[]; nextCursor?: string };
export type XalletV1Error = { error: { code: string; message: string; details?: unknown } };

export type XalletV1Status = {
  ownership: 'unowned' | 'owned';
  mode: 'observe' | 'control';
  computerId: string;
  entityId?: string;
  observedAt?: string;
  allowedActions: string[];
};

export type XalletV1SoftwarePackage = {
  id: string;
  name: string;
  roles: Array<'organizer' | 'manager' | 'builder' | 'worker' | string>;
  sourceKind?: string;
  version?: string;
  installedBy?: string;
  runtimeId?: string;
  capabilities?: string[];
  status?: string;
  ownership?: string;
  provides?: string[];
  observedByPackageId: string;
  observedAt: string;
};

export type XalletV1Installation = {
  id: string;
  name: string;
  version?: string;
  status: string;
  packageId: string;
  provides?: string[];
  observedByPackageId: string;
  observedAt: string;
};

export type XalletV1Pack = {
  id: string;
  kind: 'worker' | 'container';
  packageId?: string;
  builderPackageId?: string;
  managerPackageId?: string;
  parentPackId?: string;
  status: string;
  health?: string;
  ownership?: string;
  observedByPackageId: string;
  observedAt: string;
};

export type XalletV1ComputerPackage = XalletV1SoftwarePackage & {
  installations: XalletV1Installation[];
};

export type XalletV1Packet = {
  id: string;
  kind: 'volume' | 'network' | 'peripheral';
  name: string;
  status: string;
  capabilities?: string[];
  volume?: {
    scope?: string;
    capacityBytes?: number;
    availableBytes?: number;
    writable?: boolean;
  };
  network?: {
    online: boolean;
    privateNetwork?: boolean;
    interfaceCount?: number;
  };
  peripheral?: {
    class: string;
    count?: number;
  };
  observedByPackageId: string;
  observedAt: string;
};

export type XalletV1PacketCollection = {
  status: 'complete' | 'partial' | 'not_observed' | 'unsupported' | string;
  managedCount?: number;
  externalCount?: number;
  items: XalletV1Packet[];
  observedAt?: string;
};

export type XalletV1ComputerPackets = {
  volumes: XalletV1PacketCollection;
  networks: XalletV1PacketCollection;
  peripherals: XalletV1PacketCollection;
};

export type XalletV1ComputerRelation = {
  from: string;
  to: string;
  kind: 'provides' | 'requires' | 'hosts' | 'creates' | 'contains' | 'observes' | 'uses';
  evidence?: string[];
  confidence?: string;
  observedByPackageId: string;
  observedAt: string;
};

export type XalletV1ComputerLoadSummary = {
  observedLoadCount?: number;
  currentPlacementLoadCount?: number;
  unplannedLoadCount?: number;
  historicalLoadCount?: number;
  freshLoadCount?: number;
  staleLoadCount?: number;
  desiredRunningCount?: number;
  runningCount?: number;
  startingCount?: number;
  blockedCount?: number;
  failedCount?: number;
  unhealthyCount?: number;
};

export type XalletV1Computer = {
  nodeId: string;
  platform?: string;
  ownership: string;
  placement: string;
  trustLevel?: string;
  lastSeen?: string;
  observedAt?: string;
  health: Record<string, unknown>;
  loads: XalletV1ComputerLoadSummary;
  packageCount?: number;
  managerPackageCount?: number;
  builderPackageCount?: number;
  linkContextCount?: number;
  availableLinkContextCount?: number;
  guestComputerCount?: number;
  runningGuestComputerCount?: number;
  packages: XalletV1ComputerPackage[];
  packs: XalletV1Pack[];
  packets: XalletV1ComputerPackets;
  relations: XalletV1ComputerRelation[];
};

export type XalletV1Connection = {
  id: string;
  kind: 'account' | 'computer' | 'device';
  name: string;
  status: string;
  provider?: string;
  computerId?: string;
  capabilities?: string[];
  updatedAt: string;
};

export type XalletV1Permission = {
  id: string;
  kind: 'policy' | 'request';
  name: string;
  status: 'active' | 'disabled' | 'revoked' | 'pending' | 'approved' | 'rejected';
  subject?: string;
  actions?: string[];
  approval?: string;
  updatedAt: string;
};

export type XalletV1Capability = {
  id: string;
  kind: 'package' | 'plugin' | 'organizer' | 'runtime';
  name: string;
  status: string;
  computerId?: string;
  capabilities?: string[];
  updatedAt: string;
};

export type XalletV1ResolutionStep = {
  kind: 'capability' | 'package' | 'node' | 'manager' | 'builder' | 'container' | 'worker';
  id: string;
  role?: string;
  status?: string;
  outcome: 'requested' | 'selected' | 'observed' | 'rejected' | 'unavailable';
  message: string;
};

export type XalletV1CapabilityResolution = {
  status: 'resolved' | 'blocked' | 'unavailable' | string;
  selectedPackageId?: string;
  selectedNodeId?: string;
  steps: XalletV1ResolutionStep[];
};

export type XalletV1CapabilityExplanation = {
  capability: XalletV1Capability;
  reasons: Array<{
    type: string;
    message: string;
    packageId?: string;
    computerId?: string;
    role?: string;
    status?: string;
    capability?: string;
  }>;
  resolution: XalletV1CapabilityResolution;
};

export type XalletV1Activity = {
  id: string;
  kind: string;
  subject?: string;
  message?: string;
  occurredAt: string;
};

export type XalletV1Operation = {
  id: string;
  entityId: string;
  kind: string;
  subject: string;
  status: XalletV1OperationStatus;
  message?: string;
  result?: Record<string, unknown>;
  createdAt: string;
  updatedAt: string;
  completedAt?: string;
};

export type XalletV1Action = { action: string; input?: unknown };
