import {
  XALLET_LINK_PROTOCOL_VERSION,
  type XalletLinkEngineConfiguration,
  type XalletLinkEngineEvent,
  type XalletLinkEngineSnapshot,
} from '@xallet/runtime-core';
import NativeLinkEngine from '@/modules/xallet-link-engine';

export function isNativeLinkEngineSupported() {
  return NativeLinkEngine?.isSupported() === true;
}

export async function startNativeLinkEngine(
  configuration: Partial<Omit<XalletLinkEngineConfiguration, 'protocolVersion'>> = {},
): Promise<XalletLinkEngineSnapshot> {
  if (!NativeLinkEngine) {
    throw new Error(
      'The Xallet link engine requires an iOS or Android development build. Expo Go cannot load it.',
    );
  }

  return NativeLinkEngine.start(
    XALLET_LINK_PROTOCOL_VERSION,
    configuration.requestedNodeId,
    configuration.entityId,
  );
}

export async function stopNativeLinkEngine(): Promise<XalletLinkEngineSnapshot> {
  if (!NativeLinkEngine) {
    throw new Error('The native Xallet link engine is unavailable.');
  }
  return NativeLinkEngine.stop();
}

export async function getNativeLinkEngineSnapshot(): Promise<XalletLinkEngineSnapshot> {
  if (!NativeLinkEngine) {
    throw new Error('The native Xallet link engine is unavailable.');
  }
  return NativeLinkEngine.getSnapshot();
}

export function subscribeToNativeLinkEngineEvents(
  listener: (event: XalletLinkEngineEvent) => void,
) {
  const subscription = NativeLinkEngine?.addListener('onLinkEvent', listener);
  return () => subscription?.remove();
}
