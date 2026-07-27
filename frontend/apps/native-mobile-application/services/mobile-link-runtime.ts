import type {
  XalletLinkEngineEvent,
  XalletLinkEngineSnapshot,
  XalletNodeDiscovery,
} from '@xallet/runtime-core';
import {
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
  | 'failed';

export type MobileLinkRuntimeSnapshot = {
  status: MobileLinkRuntimeStatus;
  engine?: XalletLinkEngineSnapshot;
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
  return () => listeners.delete(listener);
}

export function ensureMobileLinkRuntimeStarted() {
  startup ??= startRuntime();
  return startup;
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
    update({ status: 'ready', engine });

    const hostUrl = process.env.EXPO_PUBLIC_XALLET_HOST_URL?.trim();
    if (!hostUrl) return runtime;

    try {
      const transport = new XalletHostTransport(hostUrl);
      const discovery = await transport.discover();
      return update({
        status: 'host-reachable',
        hostUrl: transport.baseUrl,
        discovery,
        lastError: undefined,
      });
    } catch (error) {
      return update({
        status: 'ready',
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
