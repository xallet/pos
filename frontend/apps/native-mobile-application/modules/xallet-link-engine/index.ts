import { requireOptionalNativeModule } from 'expo-modules-core';
import type { EventSubscription } from 'expo-modules-core';
import type {
  XalletCapabilityEvent,
  XalletLinkEngineEvent,
  XalletLinkEngineSnapshot,
  XalletLinkPairing,
  XalletLocalNodeIdentity,
} from '@xallet/runtime-core';
import type {
  BrowserPassportImportResult,
  BrowserPassportRecord,
  BrowserPassportSnapshot,
  BrowserPassportStatus,
} from '@/services/browser-passport';
import type {
  BrowserOpenURLEvent,
  DefaultBrowserStatus,
} from '@/services/browser-workspace';

export type NativeLinkEngineModule = {
  addListener(
    eventName: 'onLinkEvent',
    listener: (event: XalletLinkEngineEvent) => void,
  ): EventSubscription;
  addListener(
    eventName: 'onCapabilityEvent',
    listener: (event: XalletCapabilityEvent) => void,
  ): EventSubscription;
  addListener(
    eventName: 'onBrowserOpenURL',
    listener: (event: BrowserOpenURLEvent) => void,
  ): EventSubscription;
  isSupported(): boolean;
  start(
    protocolVersion: number,
    requestedNodeId?: string,
    entityId?: string,
  ): Promise<XalletLinkEngineSnapshot>;
  stop(): Promise<XalletLinkEngineSnapshot>;
  getSnapshot(): Promise<XalletLinkEngineSnapshot>;
  getIdentity(): Promise<XalletLocalNodeIdentity>;
  signPairingClaim(
    token: string,
    nodeId: string,
    entityId: string,
    nodeKind: string,
    peerRole: string,
    parentNodeId: string,
    placement: string,
    platform: string,
    publicKey: string,
  ): Promise<string>;
  savePairing(
    hostUrl: string,
    entityId: string,
    syncCursor: string | null,
    pairedAt: string,
  ): Promise<XalletLinkPairing>;
  getPairing(): Promise<XalletLinkPairing | null>;
  clearPairing(): Promise<void>;
  getCapabilityInbox(limit: number): Promise<XalletCapabilityEvent[]>;
  acknowledgeCapabilityEvents(eventIds: string[]): Promise<number>;
  openKeyboardSettings(): Promise<boolean>;
  getMobileExtensionRegistry(): Promise<string | null>;
  getKeyboardProjection(): Promise<string | null>;
  setMobileExtensionState(registryJson: string, projectionJson: string): Promise<void>;
  getBrowserPassportStatus(): BrowserPassportStatus;
  requestBrowserPassportImport(): Promise<BrowserPassportImportResult>;
  getBrowserPassportSnapshot(): Promise<BrowserPassportSnapshot>;
  listBrowserPassportRecords(kind: string | null, limit: number): Promise<BrowserPassportRecord[]>;
  takePendingBrowserURL(): string | null;
  saveBrowserBookmark(url: string, title: string | null): Promise<BrowserPassportSnapshot>;
  getDefaultBrowserStatus(): DefaultBrowserStatus;
  requestDefaultBrowserRole(): Promise<{
    state: 'already-default' | 'system-prompt-opened';
  }>;
};

export default requireOptionalNativeModule<NativeLinkEngineModule>('XalletLinkEngine');
