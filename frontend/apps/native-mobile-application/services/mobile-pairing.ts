import { Platform } from 'react-native';
import type {
  XalletLinkPairing,
  XalletNodeRecordInput,
  XalletPairingClaimResult,
} from '@xallet/runtime-core';
import { XalletHostTransport } from '@/services/host-transport';
import {
  getNativeLinkIdentity,
  saveNativeLinkPairing,
  signNativePairingClaim,
} from '@/services/link-engine';
import {
  applyMobileLinkPairing,
  ensureMobileLinkRuntimeStarted,
} from '@/services/mobile-link-runtime';

const MOBILE_LINK_CAPABILITIES = [
  'link.lifecycle',
  'link.identity',
  'link.pairing',
  'link.sync',
  'mobile.shareSheet',
  'approval.prompt',
];

export type PairMobileLinkHostInput = {
  hostUrl: string;
  entityId: string;
  token: string;
};

export type PairMobileLinkHostResult = {
  claim: XalletPairingClaimResult;
  pairing: XalletLinkPairing;
};

export async function pairMobileLinkHost(
  input: PairMobileLinkHostInput,
): Promise<PairMobileLinkHostResult> {
  const token = input.token.trim();
  const entityId = input.entityId.trim();
  if (!token) throw new Error('A pairing token is required.');
  if (!entityId) throw new Error('An entity id is required.');
  if (Platform.OS !== 'ios' && Platform.OS !== 'android') {
    throw new Error('Mobile pairing requires an iOS or Android development build.');
  }

  await ensureMobileLinkRuntimeStarted();
  const identity = await getNativeLinkIdentity();
  const transport = new XalletHostTransport(input.hostUrl);
  const discovery = await transport.discover();
  if (!discovery.roles.includes('link') || !discovery.placements.includes('device')) {
    throw new Error('This Xallet host does not accept mobile link nodes.');
  }

  const node: XalletNodeRecordInput = {
    nodeId: identity.nodeId,
    entityId,
    role: 'link',
    placement: 'device',
    platform: Platform.OS,
    capabilities: MOBILE_LINK_CAPABILITIES,
    publicKey: identity.publicKey,
    trustLevel: 'untrusted',
  };
  const signature = await signNativePairingClaim(token, node);
  const claim = await transport.claimPairing({ token, node, signature });
  if (claim.node.nodeId !== identity.nodeId || claim.node.publicKey !== identity.publicKey) {
    throw new Error('The Xallet host returned a different node identity.');
  }

  const pairing = await saveNativeLinkPairing({
    hostUrl: transport.baseUrl,
    entityId,
    pairedAt: new Date().toISOString(),
    syncCursor: claim.syncCursor ?? claim.node.syncCursor,
  });
  applyMobileLinkPairing(pairing, claim.discovery);
  return { claim, pairing };
}
