import { XalletMobileLinkCapabilities } from '@xallet/runtime';
import { mobileLinkClient } from '@/services/mobile-link-client';
import type { LinkSyncState } from '@xallet/link';

export type MobileSyncState = LinkSyncState;
export const MOBILE_LINK_CAPABILITIES = [...XalletMobileLinkCapabilities];
export const getMobileSyncState = () => mobileLinkClient.getSyncState();
export const subscribeToMobileSync = (listener: (state: MobileSyncState) => void) => mobileLinkClient.subscribeSync(listener);
export const runMobileSync = () => mobileLinkClient.sync();
export const pushPendingCapabilities = () => mobileLinkClient.pushPendingCapabilities();
export const reportNodeSeen = () => mobileLinkClient.reportNodeSeen();
export async function syncWhenAvailable() {
  if (!mobileLinkClient.getSnapshot().pairing) return false;
  try { await mobileLinkClient.sync(); return true; } catch { return false; }
}
export function resetMobileSync() { /* Peer cursor and deduplication are scoped to this installed client instance. */ }
