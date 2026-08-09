import type {
  XalletControlEvent,
  XalletNodeRecordInput,
} from '@xallet/runtime-core';
import { Platform } from 'react-native';
import { XalletHostTransport } from '@/services/host-transport';
import { getNativeCapabilityInbox } from '@/services/link-engine';
import { getMobileLinkRuntimeSnapshot } from '@/services/mobile-link-runtime';

export type MobileSyncState = {
  status: 'idle' | 'syncing' | 'synced' | 'error';
  pushedCount: number;
  pulledCount: number;
  lastSyncAt?: string;
  lastError?: string;
  inbound: XalletControlEvent[];
};

type MobileSyncListener = (state: MobileSyncState) => void;

export const MOBILE_LINK_CAPABILITIES = [
  'link.lifecycle',
  'link.identity',
  'link.pairing',
  'link.sync',
  'mobile.shareSheet',
  'approval.prompt',
];

const IDLE_STATE: MobileSyncState = {
  status: 'idle',
  pushedCount: 0,
  pulledCount: 0,
  inbound: [],
};

let state: MobileSyncState = { ...IDLE_STATE };
let cursor = '';
let pushedIds = new Set<string>();
const listeners = new Set<MobileSyncListener>();

export function getMobileSyncState() {
  return state;
}

export function subscribeToMobileSync(listener: MobileSyncListener) {
  listeners.add(listener);
  listener(state);
  return () => {
    listeners.delete(listener);
  };
}

export async function runMobileSync(): Promise<MobileSyncState> {
  const runtime = getMobileLinkRuntimeSnapshot();
  if (!runtime.pairing || !runtime.identity?.nodeId) {
    throw new Error('Pairing with a Xallet host is required before syncing.');
  }

  setState({ status: 'syncing', lastError: undefined });
  try {
    const transport = new XalletHostTransport(runtime.pairing.hostUrl);

    const pushed = await pushCapabilityEvents(transport, runtime);
    const pulled = await pullControlEvents(transport, runtime);

    setState({
      status: 'synced',
      pushedCount: pushed,
      pulledCount: pulled.length,
      lastSyncAt: new Date().toISOString(),
      lastError: undefined,
      inbound: pulled,
    });
    return state;
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error);
    setState({ status: 'error', lastError: message });
    throw error;
  }
}

export async function pushPendingCapabilities(): Promise<number> {
  const runtime = getMobileLinkRuntimeSnapshot();
  if (!runtime.pairing || !runtime.identity?.nodeId) return 0;
  const transport = new XalletHostTransport(runtime.pairing.hostUrl);
  return pushCapabilityEvents(transport, runtime);
}

export async function reportNodeSeen(): Promise<void> {
  const runtime = getMobileLinkRuntimeSnapshot();
  if (!runtime.pairing || !runtime.identity?.nodeId || !runtime.identity.publicKey) return;
  const node: XalletNodeRecordInput = {
    nodeId: runtime.identity.nodeId,
    entityId: runtime.pairing.entityId,
    role: 'link',
    roles: ['link'],
    placement: 'device',
    platform: Platform.OS,
    capabilities: MOBILE_LINK_CAPABILITIES,
    publicKey: runtime.identity.publicKey,
    trustLevel: 'paired',
  };
  const transport = new XalletHostTransport(runtime.pairing.hostUrl);
  await transport.reportNodeSeen(runtime.identity.nodeId, node);
}

export async function syncWhenAvailable(): Promise<boolean> {
  const runtime = getMobileLinkRuntimeSnapshot();
  if (!runtime.pairing) return false;
  try {
    await runMobileSync();
    return true;
  } catch {
    return false;
  }
}

async function pushCapabilityEvents(
  transport: XalletHostTransport,
  runtime: ReturnType<typeof getMobileLinkRuntimeSnapshot>,
): Promise<number> {
  const inbox = await getNativeCapabilityInbox(100);
  const pending = inbox.filter((item) => !pushedIds.has(item.id));
  if (pending.length === 0) return 0;

  const events: XalletControlEvent[] = pending.map((item) => ({
    id: item.id,
    entityId: runtime.pairing?.entityId ?? '',
    nodeId: runtime.identity?.nodeId,
    kind: `${item.capability}:${item.kind}`,
    payload: {
      source: item.source,
      createdAt: item.createdAt,
      receivedAt: item.receivedAt,
      body: item.payload,
    },
    occurredAt: item.createdAt,
  }));

  await transport.sendEvents({
    sourceNodeId: runtime.identity?.nodeId ?? '',
    events,
  });

  for (const item of pending) pushedIds.add(item.id);
  return pending.length;
}

async function pullControlEvents(
  transport: XalletHostTransport,
  runtime: ReturnType<typeof getMobileLinkRuntimeSnapshot>,
): Promise<XalletControlEvent[]> {
  const page = await transport.readEvents(cursor || undefined, 50);
  cursor = page.nextCursor ?? cursor;
  return page.events;
}

function setState(patch: Partial<MobileSyncState>) {
  state = { ...state, ...patch };
  listeners.forEach((listener) => listener(state));
}

export function resetMobileSync() {
  cursor = '';
  pushedIds = new Set<string>();
  state = { ...IDLE_STATE };
  listeners.forEach((listener) => listener(state));
}