import { requireOptionalNativeModule } from 'expo-modules-core';
import type { EventSubscription } from 'expo-modules-core';
import type {
  XalletLinkEngineEvent,
  XalletLinkEngineSnapshot,
  XalletLinkPairing,
  XalletLocalNodeIdentity,
} from '@xallet/runtime-core';

export type NativeLinkEngineModule = {
  addListener(
    eventName: 'onLinkEvent',
    listener: (event: XalletLinkEngineEvent) => void,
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
    role: string,
    placement: string,
    platform: string,
    publicKey: string,
    roles: string[],
  ): Promise<string>;
  savePairing(
    hostUrl: string,
    entityId: string,
    syncCursor: string | null,
    pairedAt: string,
  ): Promise<XalletLinkPairing>;
  getPairing(): Promise<XalletLinkPairing | null>;
  clearPairing(): Promise<void>;
};

export default requireOptionalNativeModule<NativeLinkEngineModule>('XalletLinkEngine');
