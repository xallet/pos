import { mobileLinkClient } from '@/services/mobile-link-client';
import type { LinkRuntimeSnapshot } from '@xallet/link';

export type MobileLinkRuntimeStatus = LinkRuntimeSnapshot['status'];
export type MobileLinkRuntimeSnapshot = LinkRuntimeSnapshot;

export const getMobileLinkRuntimeSnapshot = () => mobileLinkClient.getSnapshot();
export const subscribeToMobileLinkRuntime = (listener: (snapshot: MobileLinkRuntimeSnapshot) => void) => mobileLinkClient.subscribe(listener);
export const ensureMobileLinkRuntimeStarted = () => mobileLinkClient.start();
export const forgetMobileLinkPairing = () => mobileLinkClient.forgetPairing();
