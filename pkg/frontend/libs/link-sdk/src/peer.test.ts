import assert from 'node:assert/strict';
import test from 'node:test';
import { LinkPeerClient, type LinkPeerAdapter, type LinkPairingStore } from './peer';
import type { XalletLinkEngineSnapshot, XalletLinkPairing, XalletLocalNodeIdentity } from '@xallet/runtime';

function fixture(nodeId: string, pairing: XalletLinkPairing | null) {
  const identity: XalletLocalNodeIdentity = { nodeId, publicKey: `key-${nodeId}`, createdAt: '2026-01-01T00:00:00.000Z', storage: 'keychain' };
  const stored = { value: pairing };
  const adapter: LinkPeerAdapter = {
    platform: 'ios', isSupported: () => true,
    start: async (): Promise<XalletLinkEngineSnapshot> => ({ protocolVersion: 1, nodeId, peerRole: 'link', platform: 'ios', state: 'running', capabilities: ['link.identity'], updatedAt: '2026-01-01T00:00:00.000Z' }),
    getIdentity: async () => identity,
    signPairingClaim: async () => 'signature',
    getPairing: async () => stored.value,
    savePairing: async input => ({ ...input, nodeId, publicKey: identity.publicKey }),
    clearPairing: async () => { stored.value = null; },
    getCapabilityInbox: async () => [],
    acknowledgeCapabilityEvents: async () => 0,
  };
  const store: LinkPairingStore = { read: async () => stored.value, write: async value => { stored.value = value; }, clear: async () => { stored.value = null; } };
  return new LinkPeerClient({ adapter, pairingStore: store });
}

test('each app installation keeps its own Link identity and pairing state', async () => {
  const appA = fixture('peer-app-a', { hostUrl: 'http://127.0.0.1:8888', nodeId: 'peer-app-a', entityId: 'entity-a', publicKey: 'key-peer-app-a', pairedAt: '2026-01-01T00:00:00.000Z' });
  const appB = fixture('peer-app-b', null);
  await Promise.all([appA.start(), appB.start()]);
  assert.equal(appA.getSnapshot().identity?.nodeId, 'peer-app-a');
  assert.equal(appB.getSnapshot().identity?.nodeId, 'peer-app-b');
  assert.equal(appA.getSnapshot().status, 'paired');
  assert.equal(appB.getSnapshot().pairing, undefined);
  await appB.forgetPairing();
  assert.equal(appA.getSnapshot().pairing?.entityId, 'entity-a');
});
