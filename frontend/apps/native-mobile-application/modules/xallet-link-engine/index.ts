import { requireOptionalNativeModule } from 'expo-modules-core';
import type { EventSubscription } from 'expo-modules-core';
import type {
  XalletLinkEngineEvent,
  XalletLinkEngineSnapshot,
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
};

export default requireOptionalNativeModule<NativeLinkEngineModule>('XalletLinkEngine');
