import { requireOptionalNativeModule } from 'expo-modules-core';
import type { XalletLinkEngineSnapshot } from '@xallet/runtime-core';

export type NativeLinkEngineModule = {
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

