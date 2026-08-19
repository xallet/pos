import { invoke } from '@tauri-apps/api/core';
import type {
  XalletControlEvent,
  XalletLocalNodeIdentity,
  XalletNearbyFile,
  XalletNearbyPeer,
  XalletNearbySession,
  XalletNearbySnapshot,
  XalletNodeRecord,
  XalletPairingToken,
} from '@xallet/runtime-core';

export type DesktopPort = {
  name: string;
  port: number;
  protocol: string;
};

export type DesktopTarget = {
  id: string;
  name: string;
  kind: string;
  driver: string;
  action: string;
  command: string;
  supported: boolean;
  message: string;
};

export type BrowserExtensionDir = {
  package: string;
  path: string;
  browser: string;
};

export type DesktopBrowser = {
  id: string;
  name: string;
  kind: string;
  detected: boolean;
  path?: string;
  extensionUrl: string;
  loadSteps: string[];
  outputDir?: string;
};

export type BrowserLinksState = {
  browsers: DesktopBrowser[];
  extensions: BrowserExtensionDir[];
  anyBuilt: boolean;
  buildCommand: string;
};

export type DesktopProfile = {
  peerRole: 'link';
  parentNodeId?: string;
  features: string;
  host: boolean;
  macosVirtualization: boolean;
  capabilities: string[];
  gatewayUrl: string;
};

export type DesktopRuntimeInventory = {
  schema: string;
  nodeId: string;
  entityId: string;
  objects: DesktopRuntimeObject[];
  layers: DesktopRuntimeLayer[];
  relations: DesktopRuntimeRelation[];
  managers: DesktopRuntimeManager[];
  packages: DesktopRuntimePackage[];
  observedAt: string;
};
export type DesktopRuntimeObject = { id: string; kind: string; name?: string; pid?: number; parentId?: string; managerId?: string; layerId?: string; status?: string; ownership: string; cpuPercent?: number; memoryBytes?: number };
export type DesktopRuntimeLayer = { id: string; name?: string; kind: string; sourceKind?: string; managerId?: string };
export type DesktopRuntimeRelation = { from: string; to: string; kind: string; evidence?: string[]; confidence?: string };
export type DesktopRuntimeManager = { id: string; name: string; managerType: string; version?: string; binary?: string; capabilities: string[]; ownership: string };
export type DesktopRuntimePackage = { id: string; name: string; version?: string; managerId: string; status: string };

export type DesktopService = {
  id: string;
  name: string;
  summary: string;
  category: string;
  features?: string[];
  status: 'stopped' | 'running' | 'starting' | 'failed' | 'deployed';
  message: string;
  ports: DesktopPort[];
  targets: DesktopTarget[];
  logs: string[];
  updatedAt: string;
};

export type NativeApp = {
  GetServices: () => Promise<DesktopService[]>;
  GetGatewayStatus: () => Promise<string>;
  GetNodeIdentity: () => Promise<XalletLocalNodeIdentity>;
  GetNodes: () => Promise<XalletNodeRecord[]>;
  CreatePairingToken: (entityId: string, peerRole: string) => Promise<XalletPairingToken>;
  GetSyncEvents: () => Promise<XalletControlEvent[]>;
  StartNearbySession: () => Promise<XalletNearbySession>;
  StopNearbySession: () => Promise<void>;
  GetNearbySnapshot: () => Promise<XalletNearbySnapshot>;
  ApproveNearbyPeer: (peerId: string, approve: boolean) => Promise<XalletNearbyPeer>;
  SelectNearbyFiles: () => Promise<XalletNearbyFile[]>;
  OpenNearbyInbox: () => Promise<void>;
  NearbyQRCode: (address: string) => Promise<string>;
  RunTarget: (serviceId: string, targetId: string) => Promise<DesktopService>;
  StopLocal: (serviceId: string) => Promise<DesktopService>;
  RefreshService: (serviceId: string) => Promise<DesktopService>;
  RefreshLogs: (serviceId: string) => Promise<DesktopService>;
  GetBrowserLinks: () => Promise<BrowserLinksState>;
  OpenBrowserPath: (path: string) => Promise<void>;
  LaunchBrowserExtension: (browserId: string) => Promise<void>;
  SaveEntityRecoveryFile: (fileName: string, bundle: unknown) => Promise<string | null>;
  GetDesktopProfile: () => Promise<DesktopProfile>;
  GetRuntimeInventories: () => Promise<DesktopRuntimeInventory[]>;
};

declare global {
  interface Window {
    __TAURI_INTERNALS__?: unknown;
  }
}

const tauriApp: NativeApp = {
  GetServices: () => invoke('get_services'),
  GetGatewayStatus: () => invoke('get_gateway_status'),
  GetNodeIdentity: () => invoke('get_node_identity'),
  GetNodes: () => invoke('get_nodes'),
  CreatePairingToken: (entityId, peerRole) =>
    invoke('create_pairing_token', { entityId, peerRole }),
  GetSyncEvents: () => invoke('get_sync_events'),
  StartNearbySession: () => invoke('start_nearby_session'),
  StopNearbySession: () => invoke('stop_nearby_session'),
  GetNearbySnapshot: () => invoke('get_nearby_snapshot'),
  ApproveNearbyPeer: (peerId, approve) =>
    invoke('approve_nearby_peer', { peerId, approve }),
  SelectNearbyFiles: () => invoke('select_nearby_files'),
  OpenNearbyInbox: () => invoke('open_nearby_inbox'),
  NearbyQRCode: (address) => invoke('nearby_qr_code', { address }),
  RunTarget: (serviceId, targetId) => invoke('run_target', { serviceId, targetId }),
  StopLocal: (serviceId) => invoke('stop_local', { serviceId }),
  RefreshService: (serviceId) => invoke('refresh_service', { serviceId }),
  RefreshLogs: (serviceId) => invoke('refresh_logs', { serviceId }),
  GetBrowserLinks: () => invoke('get_browser_links'),
  OpenBrowserPath: (path) => invoke('open_browser_path', { path }),
  LaunchBrowserExtension: (browserId) => invoke('launch_browser_extension', { browserId }),
  SaveEntityRecoveryFile: (fileName, bundle) => invoke('save_entity_recovery_file', { fileName, bundle }),
  GetDesktopProfile: () => invoke('get_desktop_profile'),
  GetRuntimeInventories: () => invoke('get_runtime_inventories'),
};

export function nativeApp(): NativeApp | undefined {
  return window.__TAURI_INTERNALS__ ? tauriApp : undefined;
}

export async function callNative<T>(
  method: keyof NativeApp,
  ...args: unknown[]
): Promise<T> {
  const app = nativeApp();
  const fn = app?.[method] as ((...values: unknown[]) => Promise<T>) | undefined;
  if (!fn) {
    throw new Error('Native desktop bridge is unavailable. Run this app through Tauri.');
  }
  return fn(...args);
}
