import type {
  XalletLinkEngineEvent,
  XalletLinkEngineSnapshot,
  XalletLinkPairing,
  XalletLocalNodeIdentity,
  XalletNodeDiscovery,
} from '@xallet/runtime-core';
import {
  clearNativeLinkPairing,
  getNativeLinkIdentity,
  getNativeLinkPairing,
  isNativeLinkEngineSupported,
  startNativeLinkEngine,
  subscribeToNativeLinkEngineEvents,
} from '@/services/link-engine';
import { XalletHostTransport } from '@/services/host-transport';

export type MobileLinkRuntimeStatus =
  | 'idle'
  | 'unsupported'
  | 'starting'
  | 'ready'
  | 'host-reachable'
  | 'paired'
  | 'failed';

export type MobileLinkRuntimeSnapshot = {
  status: MobileLinkRuntimeStatus;
  engine?: XalletLinkEngineSnapshot;
  identity?: XalletLocalNodeIdentity;
  pairing?: XalletLinkPairing;
  hostUrl?: string;
  discovery?: XalletNodeDiscovery;
  lastEvent?: XalletLinkEngineEvent;
  lastError?: string;
};

type RuntimeListener = (snapshot: MobileLinkRuntimeSnapshot) => void;

let runtime: MobileLinkRuntimeSnapshot = { status: 'idle' };
let startup: Promise<MobileLinkRuntimeSnapshot> | undefined;
let removeNativeListener: (() => void) | undefined;
const listeners = new Set<RuntimeListener>();

export function getMobileLinkRuntimeSnapshot() {
  return runtime;
}

export function subscribeToMobileLinkRuntime(listener: RuntimeListener) {
  listeners.add(listener);
  listener(runtime);
  return () => {
    listeners.delete(listener);
  };
}

export function ensureMobileLinkRuntimeStarted() {
  startup ??= startRuntime();
  return startup;
}

export function applyMobileLinkPairing(
  pairing: XalletLinkPairing,
  discovery?: XalletNodeDiscovery,
) {
  return update({
    status: 'paired',
    pairing,
    hostUrl: pairing.hostUrl,
    discovery: discovery ?? runtime.discovery,
    lastError: undefined,
  });
}

export async function forgetMobileLinkPairing() {
  await clearNativeLinkPairing();
  return update({
    status: 'ready',
    pairing: undefined,
    hostUrl: process.env.EXPO_PUBLIC_XALLET_HOST_URL?.trim(),
    lastError: undefined,
  });
}

async function startRuntime(): Promise<MobileLinkRuntimeSnapshot> {
  if (!isNativeLinkEngineSupported()) {
    return update({ status: 'unsupported' });
  }

  update({ status: 'starting', lastError: undefined });
  removeNativeListener ??= subscribeToNativeLinkEngineEvents((event) => {
    update({ engine: event.snapshot, lastEvent: event });
  });

  try {
    const engine = await startNativeLinkEngine();
    const [identity, pairing] = await Promise.all([
      getNativeLinkIdentity(),
      getNativeLinkPairing(),
    ]);
    update({
      status: pairing ? 'paired' : 'ready',
      engine,
      identity,
      pairing: pairing ?? undefined,
      hostUrl: pairing?.hostUrl,
    });

    const hostUrl = pairing?.hostUrl ?? process.env.EXPO_PUBLIC_XALLET_HOST_URL?.trim();
    if (!hostUrl) return runtime;

    try {
      const transport = new XalletHostTransport(hostUrl);
      const discovery = await transport.discover();
      return update({
        status: pairing ? 'paired' : 'host-reachable',
        hostUrl: transport.baseUrl,
        discovery,
        lastError: undefined,
      });
    } catch (error) {
      return update({
        status: pairing ? 'paired' : 'ready',
        hostUrl,
        lastError: error instanceof Error ? error.message : String(error),
      });
    }
  } catch (error) {
    return update({
      status: 'failed',
      lastError: error instanceof Error ? error.message : String(error),
    });
  }
}

function update(patch: Partial<MobileLinkRuntimeSnapshot>) {
  runtime = { ...runtime, ...patch };
  listeners.forEach((listener) => listener(runtime));
  return runtime;
}
