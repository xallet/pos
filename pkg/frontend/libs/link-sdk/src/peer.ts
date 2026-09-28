import {
  XALLET_LINK_PROTOCOL_VERSION,
  XalletMobileLinkCapabilities,
  type XalletCapabilityEvent,
  type XalletLinkEngineSnapshot,
  type XalletLinkPairing,
  type XalletLocalNodeIdentity,
  type XalletNodeDiscovery,
  type XalletNodeRecordInput,
  type XalletPairingClaimResult,
  type XalletControlEvent,
} from '@xallet/runtime';
import { XalletHostTransport, type XalletHostTransportOptions } from './host-transport';

export type LinkPlatform = 'ios' | 'android' | 'web' | 'desktop' | 'server';
export type LinkRuntimeStatus = 'idle' | 'unsupported' | 'starting' | 'ready' | 'host-reachable' | 'paired' | 'failed';
export type LinkRuntimeSnapshot = {
  status: LinkRuntimeStatus;
  engine?: XalletLinkEngineSnapshot;
  identity?: XalletLocalNodeIdentity;
  pairing?: XalletLinkPairing;
  hostUrl?: string;
  discovery?: XalletNodeDiscovery;
  lastError?: string;
};

/** All operating-system and app-installation state is supplied by the embedding application. */
export interface LinkPeerAdapter {
  readonly platform: LinkPlatform;
  isSupported(): boolean;
  start(): Promise<XalletLinkEngineSnapshot>;
  stop?(): Promise<XalletLinkEngineSnapshot>;
  getIdentity(): Promise<XalletLocalNodeIdentity>;
  signPairingClaim(token: string, node: XalletNodeRecordInput): Promise<string>;
  getPairing(): Promise<XalletLinkPairing | null>;
  savePairing(pairing: Omit<XalletLinkPairing, 'nodeId' | 'publicKey'>): Promise<XalletLinkPairing>;
  clearPairing(): Promise<void>;
  getCapabilityInbox(limit: number): Promise<XalletCapabilityEvent[]>;
  acknowledgeCapabilityEvents(eventIds: string[]): Promise<number>;
  subscribe?(listener: (snapshot: XalletLinkEngineSnapshot) => void): () => void;
}

export interface LinkPairingStore {
  read(): Promise<XalletLinkPairing | null>;
  write(pairing: XalletLinkPairing): Promise<void>;
  clear(): Promise<void>;
}

export interface LinkClock { now(): Date }
export interface LinkLifecycle { onStart?(listener: () => void): () => void; onStop?(listener: () => void): () => void }

export type LinkPeerClientOptions = {
  adapter: LinkPeerAdapter;
  pairingStore?: LinkPairingStore;
  initialHostUrl?: string;
  fetch?: typeof fetch;
  timeoutMs?: number;
  clock?: LinkClock;
  lifecycle?: LinkLifecycle;
};

export type LinkPairInput = { hostUrl: string; entityId: string; token: string; capabilities?: string[] };
export type LinkPairResult = { claim: XalletPairingClaimResult; pairing: XalletLinkPairing };
export type LinkSyncState = { status: 'idle' | 'syncing' | 'synced' | 'error'; pushedCount: number; pulledCount: number; lastSyncAt?: string; lastError?: string; inbound: XalletControlEvent[] };

/** One instance represents one installed application's Link peer. Never use a process-wide identity singleton. */
export class LinkPeerClient {
  private snapshot: LinkRuntimeSnapshot = { status: 'idle' };
  private listeners = new Set<(snapshot: LinkRuntimeSnapshot) => void>();
  private startup?: Promise<LinkRuntimeSnapshot>;
  private pushedIds = new Set<string>();
  private cursor = '';
  private syncState: LinkSyncState = { status: 'idle', pushedCount: 0, pulledCount: 0, inbound: [] };
  private syncListeners = new Set<(state: LinkSyncState) => void>();
  private removeAdapterListener?: () => void;
  private removeLifecycleListeners: Array<() => void> = [];
  private readonly clock: LinkClock;
  private readonly transportOptions: XalletHostTransportOptions;

  constructor(private readonly options: LinkPeerClientOptions) {
    this.clock = options.clock ?? { now: () => new Date() };
    this.transportOptions = { fetch: options.fetch, timeoutMs: options.timeoutMs };
    const onStart = options.lifecycle?.onStart?.(() => { void this.start(); });
    const onStop = options.lifecycle?.onStop?.(() => { void this.stop(); });
    if (onStart) this.removeLifecycleListeners.push(onStart);
    if (onStop) this.removeLifecycleListeners.push(onStop);
  }

  getSnapshot() { return this.snapshot; }
  getSyncState() { return this.syncState; }
  subscribe(listener: (snapshot: LinkRuntimeSnapshot) => void) { this.listeners.add(listener); listener(this.snapshot); return () => this.listeners.delete(listener); }
  subscribeSync(listener: (state: LinkSyncState) => void) { this.syncListeners.add(listener); listener(this.syncState); return () => this.syncListeners.delete(listener); }
  start() { this.startup ??= this.startRuntime(); return this.startup; }

  async stop() {
    if (this.options.adapter.stop) {
      const engine = await this.options.adapter.stop();
      this.update({ status: 'idle', engine });
    }
    this.removeAdapterListener?.();
    this.removeAdapterListener = undefined;
    this.startup = undefined;
  }

  dispose() {
    this.removeAdapterListener?.();
    this.removeAdapterListener = undefined;
    this.removeLifecycleListeners.forEach(remove => remove());
    this.removeLifecycleListeners = [];
    this.listeners.clear();
    this.syncListeners.clear();
  }

  async forgetPairing() {
    await this.options.adapter.clearPairing();
    await this.options.pairingStore?.clear();
    return this.update({ status: 'ready', pairing: undefined, hostUrl: this.options.initialHostUrl?.trim() || undefined, lastError: undefined });
  }

  async pair(input: LinkPairInput): Promise<LinkPairResult> {
    const token = input.token.trim(); const entityId = input.entityId.trim();
    if (!token || !entityId) throw new Error('A pairing token and entity id are required.');
    if (!this.options.adapter.isSupported()) throw new Error('The Link peer adapter is unavailable on this platform.');
    await this.start();
    const identity = await this.options.adapter.getIdentity();
    const transport = this.createTransport(input.hostUrl);
    const discovery = await transport.discover();
    if (!discovery.peerRoles?.includes('link') || !discovery.placements.includes('device')) throw new Error('This Xallet host does not accept device Link peers.');
    const node: XalletNodeRecordInput = {
      nodeId: identity.nodeId, entityId, peerRole: 'link', placement: 'device', platform: this.options.adapter.platform,
      capabilities: input.capabilities ?? [...XalletMobileLinkCapabilities], publicKey: identity.publicKey, trustLevel: 'untrusted',
    };
    const signature = await this.options.adapter.signPairingClaim(token, node);
    const claim = await transport.claimPairing({ token, node, signature });
    const claimedPeer = claim.node.peers.find(peer => peer.peerId === identity.nodeId);
    if (claim.node.nodeId !== identity.nodeId || claimedPeer?.publicKey !== identity.publicKey) throw new Error('The Xallet host returned a different node identity.');
    const pairing = await this.options.adapter.savePairing({ hostUrl: transport.baseUrl, entityId, pairedAt: this.clock.now().toISOString(), syncCursor: claim.syncCursor ?? claimedPeer?.syncCursor });
    await this.options.pairingStore?.write(pairing);
    this.update({ status: 'paired', pairing, hostUrl: pairing.hostUrl, discovery: claim.discovery, lastError: undefined });
    return { claim, pairing };
  }

  async sync(): Promise<LinkSyncState> {
    const runtime = this.snapshot;
    if (!runtime.pairing || !runtime.identity?.nodeId) throw new Error('Pairing with a Xallet host is required before syncing.');
    this.setSync({ status: 'syncing', lastError: undefined });
    try {
      const transport = this.createTransport(runtime.pairing.hostUrl);
      const pushed = await this.pushCapabilities(transport, runtime);
      const page = await transport.readEvents(this.cursor || runtime.pairing.syncCursor, 50);
      this.cursor = page.nextCursor ?? this.cursor;
      const pulled = page.events;
      const synced = this.setSync({ status: 'synced', pushedCount: pushed, pulledCount: pulled.length, lastSyncAt: this.clock.now().toISOString(), inbound: pulled, lastError: undefined });
      return synced;
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      this.setSync({ status: 'error', lastError: message });
      throw error;
    }
  }

  async pushPendingCapabilities() {
    const { pairing, identity } = this.snapshot;
    if (!pairing || !identity?.nodeId) return 0;
    return this.pushCapabilities(this.createTransport(pairing.hostUrl), this.snapshot);
  }

  async reportNodeSeen() {
    const { pairing, identity } = this.snapshot;
    if (!pairing || !identity?.nodeId || !identity.publicKey) return;
    const node: XalletNodeRecordInput = { nodeId: identity.nodeId, entityId: pairing.entityId, peerRole: 'link', placement: 'device', platform: this.options.adapter.platform, capabilities: [...XalletMobileLinkCapabilities], publicKey: identity.publicKey, trustLevel: 'paired' };
    await this.createTransport(pairing.hostUrl).reportNodeSeen(identity.nodeId, node);
  }

  private async startRuntime(): Promise<LinkRuntimeSnapshot> {
    if (!this.options.adapter.isSupported()) return this.update({ status: 'unsupported' });
    this.update({ status: 'starting', lastError: undefined });
    this.removeAdapterListener ??= this.options.adapter.subscribe?.(engine => this.update({ engine }));
    try {
      const [engine, identity, nativePairing, storedPairing] = await Promise.all([this.options.adapter.start(), this.options.adapter.getIdentity(), this.options.adapter.getPairing(), this.options.pairingStore?.read() ?? Promise.resolve(null)]);
      const pairing = nativePairing ?? storedPairing ?? undefined;
      this.update({ status: pairing ? 'paired' : 'ready', engine, identity, pairing, hostUrl: pairing?.hostUrl ?? (this.options.initialHostUrl?.trim() || undefined) });
      const hostUrl = pairing?.hostUrl ?? this.options.initialHostUrl?.trim();
      if (!hostUrl) return this.snapshot;
      try { const transport = this.createTransport(hostUrl); const discovery = await transport.discover(); return this.update({ status: pairing ? 'paired' : 'host-reachable', hostUrl: transport.baseUrl, discovery, lastError: undefined }); }
      catch (error) { return this.update({ status: pairing ? 'paired' : 'ready', hostUrl, lastError: error instanceof Error ? error.message : String(error) }); }
    } catch (error) { return this.update({ status: 'failed', lastError: error instanceof Error ? error.message : String(error) }); }
  }

  private createTransport(url: string) { return new XalletHostTransport(url, this.transportOptions); }
  private async pushCapabilities(transport: XalletHostTransport, runtime: LinkRuntimeSnapshot) {
    if (!runtime.pairing || !runtime.identity?.nodeId) return 0;
    const inbox = await this.options.adapter.getCapabilityInbox(100);
    const pending = inbox.filter(item => !this.pushedIds.has(item.id));
    if (!pending.length) return 0;
    const events: XalletControlEvent[] = pending.map(item => ({ id: item.id, entityId: runtime.pairing!.entityId, nodeId: runtime.identity!.nodeId, kind: `${item.capability}:${item.kind}`, payload: { source: item.source, createdAt: item.createdAt, receivedAt: item.receivedAt, body: item.payload }, occurredAt: item.createdAt }));
    await transport.sendEvents({ sourceNodeId: runtime.identity.nodeId, events });
    await this.options.adapter.acknowledgeCapabilityEvents(pending.map(item => item.id));
    pending.forEach(item => this.pushedIds.add(item.id));
    return pending.length;
  }
  private update(patch: Partial<LinkRuntimeSnapshot>) { this.snapshot = { ...this.snapshot, ...patch }; this.listeners.forEach(listener => listener(this.snapshot)); return this.snapshot; }
  private setSync(patch: Partial<LinkSyncState>) { this.syncState = { ...this.syncState, ...patch }; this.syncListeners.forEach(listener => listener(this.syncState)); return this.syncState; }
}
