import {
  XALLET_LINK_PROTOCOL_VERSION,
  type XalletCapabilityEvent,
  type XalletLinkEngineConfiguration,
  type XalletLinkEngineEvent,
  type XalletLinkEngineSnapshot,
  type XalletLinkPairing,
  type XalletLocalNodeIdentity,
  type XalletNodeRecordInput,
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

export async function getNativeLinkIdentity(): Promise<XalletLocalNodeIdentity> {
  if (!NativeLinkEngine) {
    throw new Error('The native Xallet link identity is unavailable.');
  }
  return NativeLinkEngine.getIdentity();
}

export async function signNativePairingClaim(
  token: string,
  node: XalletNodeRecordInput,
): Promise<string> {
  if (!NativeLinkEngine) {
    throw new Error('The native Xallet link identity is unavailable.');
  }
  if (!node.nodeId || !node.peerRole || !node.publicKey) {
	throw new Error('The pairing node requires nodeId, peerRole, and publicKey.');
  }
  return NativeLinkEngine.signPairingClaim(
    token,
    node.nodeId,
    node.entityId,
    node.nodeKind ?? '',
    node.peerRole,
	 node.parentNodeId ?? '',
    node.placement,
    node.platform,
    node.publicKey,
  );
}

export async function saveNativeLinkPairing(
  pairing: Omit<XalletLinkPairing, 'nodeId' | 'publicKey'>,
): Promise<XalletLinkPairing> {
  if (!NativeLinkEngine) {
    throw new Error('The native Xallet link engine is unavailable.');
  }
  return NativeLinkEngine.savePairing(
    pairing.hostUrl,
    pairing.entityId,
    pairing.syncCursor ?? null,
    pairing.pairedAt,
  );
}

export async function getNativeLinkPairing(): Promise<XalletLinkPairing | null> {
  if (!NativeLinkEngine) return null;
  return NativeLinkEngine.getPairing();
}

export async function clearNativeLinkPairing(): Promise<void> {
  if (!NativeLinkEngine) return;
  await NativeLinkEngine.clearPairing();
}

export async function getNativeCapabilityInbox(
  limit = 100,
): Promise<XalletCapabilityEvent[]> {
  if (!NativeLinkEngine) return [];
  return NativeLinkEngine.getCapabilityInbox(limit);
}

export async function acknowledgeNativeCapabilityEvents(
  eventIds: string[],
): Promise<number> {
  if (!NativeLinkEngine || eventIds.length === 0) return 0;
  return NativeLinkEngine.acknowledgeCapabilityEvents(eventIds);
}

export async function openNativeKeyboardSettings(): Promise<boolean> {
  if (!NativeLinkEngine) return false;
  return NativeLinkEngine.openKeyboardSettings();
}

export async function getNativeMobileExtensionRegistry(): Promise<string | null> {
  if (!NativeLinkEngine) return null;
  return NativeLinkEngine.getMobileExtensionRegistry();
}

export async function getNativeKeyboardProjection(): Promise<string | null> {
  if (!NativeLinkEngine) return null;
  return NativeLinkEngine.getKeyboardProjection();
}

export async function setNativeMobileExtensionState(
  registryJson: string,
  projectionJson: string,
): Promise<void> {
  if (!NativeLinkEngine) {
    throw new Error('Mobile extensions require an iOS or Android development build.');
  }
  await NativeLinkEngine.setMobileExtensionState(registryJson, projectionJson);
}

export function subscribeToNativeLinkEngineEvents(
  listener: (event: XalletLinkEngineEvent) => void,
) {
  const subscription = NativeLinkEngine?.addListener('onLinkEvent', listener);
  return () => subscription?.remove();
}

export function subscribeToNativeCapabilityEvents(
  listener: (event: XalletCapabilityEvent) => void,
) {
  const subscription = NativeLinkEngine?.addListener('onCapabilityEvent', listener);
  return () => subscription?.remove();
}
