import { XalletHubSDK } from '@xallet/browser-ext-sdk';
import {
  xalletBrowserCommandCapability,
  xalletBrowserCommandsForCapabilities,
  XalletBrowserLinkCapabilities,
  xalletLinkCommandPollSigningPayload,
  xalletLinkCommandResultSigningPayload,
  getRegistryService,
  listRegistryTargetsForBrowser,
  listRegistryServices,
  toRegistryTargetView,
} from '@xallet/runtime-core';
import type {
  XalletBrowserCommandPayload,
  XalletBrowserUseCommand,
  XalletLinkCommand,
  XalletControlEvent,
  XalletNodeDiscovery,
  XalletNodeRecord,
  XalletNodeRecordInput,
  XalletPairingClaimResult,
  XalletSyncEventBatchResult,
  XalletV1Connection,
} from '@xallet/runtime-core';

type XalletControlEventLike = {
  id?: string;
  kind: string;
  payload?: Record<string, unknown>;
  occurredAt?: string;
};

type BrowserUseCommand = XalletBrowserUseCommand;

type BrowserUseRequest = {
  type: 'BROWSER_USE_COMMAND';
  command: BrowserUseCommand;
  payload?: Record<string, unknown>;
};

type BrowserInboxCommand = Omit<XalletLinkCommand, 'payload'> & { payload: XalletBrowserCommandPayload };

type BrowserTabView = {
  id?: number;
  title?: string;
  url?: string;
};

type BrowserLinkNodeView = {
  status: 'initializing' | 'offline' | 'discovered' | 'paired' | 'syncing' | 'error';
  hostUrl: string;
  nodeId?: string;
  publicKey?: string;
  entityId?: string;
  pairedNode?: XalletNodeRecord;
  outboxDepth: number;
  syncCursor?: string;
  lastDiscoveredAt?: string;
  lastPairedAt?: string;
  lastSyncAt?: string;
  lastError?: string;
};

type BrowserUseState = {
  status: string;
  commands: BrowserUseCommand[];
  activeTab?: BrowserTabView;
  lastResult?: unknown;
  history: string[];
};

type HubRuntimeState = {
  linkNode: BrowserLinkNodeView;
  browserUse: BrowserUseState;
  peers: XalletV1Connection[];
};

type LinkIdentity = {
  nodeId: string;
  publicKey: string;
  privateKey: string;
  createdAt: string;
};

type LinkPairing = {
  hostUrl: string;
  nodeId: string;
  entityId: string;
  pairedNode: XalletNodeRecord;
  endpoints?: Record<string, string>;
  syncCursor?: string;
  pairedAt: string;
};

type PairHostRequest = {
  type: 'XALLET_PAIR_HOST';
  token: string;
  entityId: string;
  hostUrl?: string;
};

type BrowserLinkMessage =
  | { type: 'XALLET_DISCOVER_HOST'; hostUrl?: string }
  | PairHostRequest
  | { type: 'XALLET_FLUSH_OUTBOX' }
  | { type: 'XALLET_REFRESH_PEERS' };

const DEFAULT_HOST_URL = 'http://127.0.0.1:8090';
const IDENTITY_KEY = 'xalletHubLinkIdentity';
const PAIRING_KEY = 'xalletHubLinkPairing';
const OUTBOX_KEY = 'xalletHubLinkOutbox';
const HUB_BROWSER_CAPABILITIES = [
  ...XalletBrowserLinkCapabilities,
  'link.context',
  'link.outbox',
];

export default defineBackground(() => {
  console.log('Xallet Browser Extension Initialized');

  // Initialize Hub SDK
  const hub = new XalletHubSDK({
    username: 'XalletUser',
    id: 'x-12345',
  });
  let runtimeState: HubRuntimeState = {
    linkNode: {
      status: 'initializing',
      hostUrl: DEFAULT_HOST_URL,
      outboxDepth: 0,
    },
    browserUse: {
      status: 'Ready',
      commands: xalletBrowserCommandsForCapabilities(HUB_BROWSER_CAPABILITIES),
      history: ['Browser capability ready in Xallet.'],
    },
    peers: [],
  };

  browser.runtime.onMessageExternal.addListener((message, sender, sendResponse) => {
    if (message?.type === 'SPOKE_REPORT_EVENT' && sender.id) {
      reportSpokeEvent(sender.id, message.payload?.event)
        .then(sendResponse)
        .catch((error) => {
          sendResponse({ ok: false, error: error instanceof Error ? error.message : String(error) });
        });
      return true;
    }
    return undefined;
  });

  browser.runtime.onMessage.addListener((message, _sender, sendResponse) => {
    if (message.type === 'GET_HUB_RUNTIME_STATE') {
      sendResponse(runtimeState);
      return true;
    }

    if (message.type === 'GET_REGISTRY_SERVICES') {
      sendResponse(
        listRegistryServices().map((service) => ({
          ...service,
          targets: listRegistryTargetsForBrowser(service),
        })),
      );
      return true;
    }

    if (message.type === 'RUN_REGISTRY_TARGET') {
      runRegistryTarget(message.payload.serviceId, message.payload.targetId)
        .then(sendResponse)
        .catch((error) => {
          sendResponse({ ok: false, error: error instanceof Error ? error.message : String(error) });
        });
      return true;
    }

    if (isBrowserLinkMessage(message)) {
      handleLinkMessage(message).then(sendResponse).catch((error) => {
        const result = { ok: false, error: error instanceof Error ? error.message : String(error) };
        applyLinkError(result.error);
        sendResponse(result);
      });
      return true;
    }

    if (message.type === 'BROWSER_USE_COMMAND') {
      handleBrowserUseCommand(message).then(sendResponse).catch((error) => {
        const result = { ok: false, error: error instanceof Error ? error.message : String(error) };
        updateBrowserUseState({ status: 'Command failed', lastResult: result });
        sendResponse(result);
      });
      return true;
    }

    return false;
  });

  browser.tabs.onActivated.addListener(() => refreshActiveTab());
  browser.tabs.onUpdated.addListener((_tabId, changeInfo) => {
    if (changeInfo.status === 'complete') {
      refreshActiveTab();
    }
  });

  initializeLinkNode();
  refreshActiveTab();
  setInterval(() => discoverHost().catch(() => undefined), 15000);
  setInterval(() => flushOutbox().catch(() => undefined), 10000);
  setInterval(() => pollBrowserInbox().catch(() => undefined), 10000);
  setInterval(() => {
    enqueueBrowserAvailability().then(() => flushOutbox()).catch(() => undefined);
  }, 30000);

  async function runRegistryTarget(serviceId: string, targetId: string) {
    const service = getRegistryService(serviceId);
    const runner = service?.runners[targetId];
    if (!service || !runner) {
      return { ok: false, error: `Unknown registry target ${serviceId}:${targetId}` };
    }

    const target = toRegistryTargetView(targetId, runner);
    if (!target.supported) {
      return { ok: false, error: target.message };
    }

    if (runner.driver === 'browser-hub') {
      return {
        ok: true,
        status: 'ready',
        message: `${service.name} is built into the Xallet browser extension.`,
        state: runtimeState.browserUse,
      };
    }

    if (runner.driver === 'webcontainer') {
      const spoke = findSpoke('WebContainer Host');
      if (!spoke) {
        return { ok: false, error: 'Install or enable the Xallet WebContainer Runtime spoke first.' };
      }
      return browser.runtime.sendMessage(spoke.id, {
        type: 'START_SERVICE',
        payload: { serviceId },
      });
    }

    if (runner.driver === 'nodepod') {
      const spoke = findSpoke('Nodepod Runtime');
      if (!spoke) {
        return { ok: false, error: 'Install or enable the Xallet Nodepod Runtime spoke first.' };
      }
      return browser.runtime.sendMessage(spoke.id, {
        type: 'START_SERVICE',
        payload: { serviceId },
      });
    }

    if (runner.driver === 'extension-spoke') {
      const spoke = findSpoke(service.name);
      if (!spoke) {
        return {
          ok: false,
          error: `Install or enable ${runner.package ?? service.name} to use this browser capability.`,
        };
      }
      return {
        ok: true,
        status: 'ready',
        spoke,
        message: `${service.name} spoke is active.`,
      };
    }

    return {
      ok: false,
      error: `${target.name} is visible in the browser but must be executed by another Xallet host.`,
    };
  }

  function findSpoke(name: string) {
    return Array.from(hub.getRegistry().values()).find((spoke) => spoke.name === name);
  }

  async function handleBrowserUseCommand(message: BrowserUseRequest) {
    const payload = message.payload ?? {};
    appendBrowserHistory(`> ${message.command}`);

    const requiredCapability = xalletBrowserCommandCapability(message.command);
    if (!requiredCapability || !HUB_BROWSER_CAPABILITIES.includes(requiredCapability)) {
      return finishBrowserCommand(message.command, { ok: false, error: `Browser Link Package does not expose ${requiredCapability || message.command}.` });
    }

    switch (message.command) {
      case 'open_url':
        return finishBrowserCommand(message.command, await openUrl(String(payload.url ?? '')));
      case 'get_active_tab':
        return finishBrowserCommand(message.command, await getActiveTab());
      case 'observe_page':
        return finishBrowserCommand(message.command, await observePage());
      case 'click':
        return finishBrowserCommand(message.command, await clickSelector(String(payload.selector ?? '')));
      case 'type':
        return finishBrowserCommand(
          message.command,
          await typeIntoSelector(String(payload.selector ?? ''), String(payload.text ?? '')),
        );
      case 'extract_text':
        return finishBrowserCommand(message.command, await extractText(String(payload.selector ?? 'body')));
      case 'run_script':
        return finishBrowserCommand(message.command, await runScript(String(payload.script ?? '')));
      case 'screenshot':
        return finishBrowserCommand(message.command, await screenshot());
      default:
        return finishBrowserCommand(message.command, { ok: false, error: `Unsupported command: ${message.command}` });
    }
  }

  async function openUrl(url: string) {
    if (!url) {
      return { ok: false, error: 'url is required' };
    }
    const tab = await browser.tabs.create({ url });
    return { ok: true, tab: simplifyTab(tab) };
  }

  async function getActiveTab() {
    const tab = await requireActiveTab();
    return { ok: true, tab: simplifyTab(tab) };
  }

  async function observePage() {
    const tab = await requireActiveTab();
    const [result] = await browser.scripting.executeScript({
      target: { tabId: tab.id as number },
      func: (() => ({
        title: document.title,
        url: location.href,
        text: document.body?.innerText?.slice(0, 5000) ?? '',
        selection: window.getSelection()?.toString() ?? '',
      })) as unknown as () => void,
    });
    return { ok: true, tab: simplifyTab(tab), page: result.result };
  }

  async function clickSelector(selector: string) {
    if (!selector) {
      return { ok: false, error: 'selector is required' };
    }
    const tab = await requireActiveTab();
    const [result] = await browser.scripting.executeScript<[string]>({
      target: { tabId: tab.id as number },
      args: [selector],
      func: ((targetSelector: string) => {
        const element = document.querySelector<HTMLElement>(targetSelector);
        if (!element) return { ok: false, error: `No element found for ${targetSelector}` };
        element.click();
        return { ok: true };
      }) as unknown as (targetSelector: string) => void,
    });
    return { tab: simplifyTab(tab), ...(result.result as object) };
  }

  async function typeIntoSelector(selector: string, text: string) {
    if (!selector) {
      return { ok: false, error: 'selector is required' };
    }
    const tab = await requireActiveTab();
    const [result] = await browser.scripting.executeScript<[string, string]>({
      target: { tabId: tab.id as number },
      args: [selector, text],
      func: ((targetSelector: string, value: string) => {
        const element = document.querySelector<HTMLInputElement | HTMLTextAreaElement>(targetSelector);
        if (!element) return { ok: false, error: `No input found for ${targetSelector}` };
        element.focus();
        element.value = value;
        element.dispatchEvent(new Event('input', { bubbles: true }));
        element.dispatchEvent(new Event('change', { bubbles: true }));
        return { ok: true };
      }) as unknown as (targetSelector: string, value: string) => void,
    });
    return { tab: simplifyTab(tab), ...(result.result as object) };
  }

  async function extractText(selector: string) {
    const tab = await requireActiveTab();
    const [result] = await browser.scripting.executeScript<[string]>({
      target: { tabId: tab.id as number },
      args: [selector],
      func: ((targetSelector: string) => {
        const element = document.querySelector<HTMLElement>(targetSelector);
        return { ok: Boolean(element), text: element?.innerText ?? '' };
      }) as unknown as (targetSelector: string) => void,
    });
    return { tab: simplifyTab(tab), ...(result.result as object) };
  }

  async function runScript(script: string) {
    if (!script) {
      return { ok: false, error: 'script is required' };
    }
    const tab = await requireActiveTab();
    const [result] = await browser.scripting.executeScript({
      target: { tabId: tab.id as number },
      args: [script],
      func: (source: string) => {
        const execute = new Function(`return (${source});`);
        return execute();
      },
    });
    return { ok: true, tab: simplifyTab(tab), result: result.result };
  }

  async function screenshot() {
    const tab = await requireActiveTab();
    if (tab.windowId == null) {
      throw new Error('Active tab does not have a window id');
    }
    const dataUrl = await browser.tabs.captureVisibleTab(tab.windowId, { format: 'png' });
    return { ok: true, tab: simplifyTab(tab), dataUrl };
  }

  async function requireActiveTab() {
    const [tab] = await browser.tabs.query({ active: true, currentWindow: true });
    if (!tab?.id) {
      throw new Error('No active tab available');
    }
    return tab;
  }

  async function refreshActiveTab() {
    try {
      const [tab] = await browser.tabs.query({ active: true, currentWindow: true });
      const activeTab = tab ? simplifyTab(tab) : undefined;
      updateBrowserUseState({ activeTab });
      await enqueueBrowserContext(activeTab);
      await flushOutbox();
    } catch {
      updateBrowserUseState({ activeTab: undefined });
    }
  }

  async function initializeLinkNode() {
    try {
      const [identity, pairing, outbox] = await Promise.all([getOrCreateIdentity(), loadPairing(), loadOutbox()]);
      updateLinkState({
        status: pairing ? 'paired' : 'offline',
        hostUrl: pairing?.hostUrl ?? DEFAULT_HOST_URL,
        nodeId: identity.nodeId,
        publicKey: identity.publicKey,
        entityId: pairing?.entityId,
        pairedNode: pairing?.pairedNode,
        outboxDepth: outbox.length,
        syncCursor: pairing?.syncCursor,
        lastPairedAt: pairing?.pairedAt,
      });
      await discoverHost(pairing?.hostUrl ?? DEFAULT_HOST_URL);
      await enqueueBrowserAvailability();
      await flushOutbox();
    await pollBrowserInbox();
    } catch (error) {
      applyLinkError(error instanceof Error ? error.message : String(error));
    }
  }

  async function handleLinkMessage(message: BrowserLinkMessage) {
    switch (message.type) {
      case 'XALLET_DISCOVER_HOST':
        return { ok: true, discovery: await discoverHost(message.hostUrl) };
      case 'XALLET_PAIR_HOST':
        return { ok: true, claim: await pairHost(message) };
      case 'XALLET_FLUSH_OUTBOX':
        return { ok: true, result: await flushOutbox() };
      case 'XALLET_REFRESH_PEERS':
        return { ok: true, peers: await refreshPeers() };
      default:
        return { ok: false, error: 'Unsupported link-node message' };
    }
  }

  async function discoverHost(hostUrl = runtimeState.linkNode.hostUrl || DEFAULT_HOST_URL) {
    const normalizedHostUrl = normalizeHostUrl(hostUrl);
    const discovery = await hostJSON<XalletNodeDiscovery>(normalizedHostUrl, '/.well-known/xallet-node');
    updateLinkState({
      status: runtimeState.linkNode.status === 'paired' ? 'paired' : 'discovered',
      hostUrl: normalizedHostUrl,
      lastDiscoveredAt: new Date().toISOString(),
      lastError: undefined,
    });
    return discovery;
  }

  async function pairHost(message: PairHostRequest) {
    const token = message.token.trim();
    const entityId = message.entityId.trim();
    const hostUrl = normalizeHostUrl(message.hostUrl || runtimeState.linkNode.hostUrl || DEFAULT_HOST_URL);
    if (!token) {
      throw new Error('Pairing token is required.');
    }
    if (!entityId) {
      throw new Error('Entity id is required.');
    }

    const discovery = await discoverHost(hostUrl);
    const identity = await getOrCreateIdentity();
    const node = buildNodeRecordInput(identity, entityId);
    const signature = await signPairingClaim(token, node, identity);
    const claim = await hostJSON<XalletPairingClaimResult>(
      hostUrl,
      discovery.endpoints.pairingClaim ?? '/rpc/xallet.peer.v1/pairing/claim',
      { token, node, signature },
    );
    const pairing: LinkPairing = {
      hostUrl,
      nodeId: claim.node.nodeId,
      entityId,
      pairedNode: claim.node,
      endpoints: claim.discovery.endpoints,
      syncCursor: claim.syncCursor,
      pairedAt: new Date().toISOString(),
    };
    await savePairing(pairing);
    updateLinkState({
      status: 'paired',
      hostUrl,
      nodeId: identity.nodeId,
      publicKey: identity.publicKey,
      entityId,
      pairedNode: claim.node,
      syncCursor: pairing.syncCursor,
      lastPairedAt: pairing.pairedAt,
      lastError: undefined,
    });
    appendBrowserHistory('Paired browser link node with desktop host.');
    await enqueueBrowserAvailability();
    await enqueueBrowserContext(runtimeState.browserUse.activeTab);
    await flushOutbox();
    await refreshPeers();
    return claim;
  }

  async function refreshPeers() {
    const hostUrl = runtimeState.linkNode.hostUrl || DEFAULT_HOST_URL;
    try {
      const payload = await hostJSON<{ data: XalletV1Connection[] }>(hostUrl, '/v1/connections');
      runtimeState = { ...runtimeState, peers: payload.data ?? [] };
      updateLinkState({ lastError: undefined });
      return runtimeState.peers;
    } catch (error) {
      applyLinkError(error instanceof Error ? error.message : String(error));
      return runtimeState.peers;
    }
  }

  async function enqueueBrowserContext(tab?: BrowserTabView) {
    const pairing = await loadPairing();
    if (!pairing) {
      return;
    }
    const event: XalletControlEvent = {
      id: `hub_browser_${Date.now()}_${crypto.randomUUID().replace(/-/g, '').slice(0, 12)}`,
      entityId: pairing.entityId,
      nodeId: pairing.nodeId,
      kind: 'LINK_CONTEXT_ACTIVITY',
      payload: {
        tab,
        url: tab?.url,
        title: tab?.title,
        capabilities: HUB_BROWSER_CAPABILITIES,
      },
      occurredAt: new Date().toISOString(),
    };
    const outbox = await loadOutbox();
    const deduped = outbox.filter((item) => {
      if (item.kind !== event.kind) return true;
      if (item.payload?.url !== event.payload?.url) return true;
      return Date.parse(event.occurredAt) - Date.parse(item.occurredAt) > 30000;
    });
    await saveOutbox([...deduped, event].slice(-100));
  }

  // Availability is deliberately separate from page-context reporting. It
  // tells the paired host that this Link Package is alive and which declared
  // capabilities it can provide, without disclosing provider-private state.
  async function enqueueBrowserAvailability() {
    const pairing = await loadPairing();
    if (!pairing) {
      return;
    }
    const identity = await getOrCreateIdentity();
    const packageId = browserManagerId(detectBrowserPlatform());
    const contextId = await browserContextId(identity.nodeId, packageId);
    const event: XalletControlEvent = {
      id: `hub_browser_available_${Date.now()}_${crypto.randomUUID().replace(/-/g, '').slice(0, 12)}`,
      entityId: pairing.entityId,
      nodeId: pairing.nodeId,
      kind: 'LINK_CONTEXT_AVAILABLE',
      payload: {
        packageId,
        contextId,
        capabilities: HUB_BROWSER_CAPABILITIES,
      },
      occurredAt: new Date().toISOString(),
    };
    const outbox = await loadOutbox();
    const cutoff = Date.parse(event.occurredAt) - 30000;
    const deduped = outbox.filter((item) => item.kind !== event.kind || Date.parse(item.occurredAt) < cutoff);
    await saveOutbox([...deduped, event].slice(-100));
  }

  async function reportSpokeEvent(spokeId: string, event: XalletControlEventLike) {
    const pairing = await loadPairing();
    if (!pairing) {
      return { ok: false, error: 'Hub is not paired with a host yet.' };
    }
    const controlEvent: XalletControlEvent = {
      id: event.id ?? `spoke_${spokeId}_${Date.now()}_${crypto.randomUUID().replace(/-/g, '').slice(0, 12)}`,
      entityId: pairing.entityId,
      nodeId: pairing.nodeId,
      sourceNodeId: pairing.nodeId,
      kind: event.kind,
      payload: { ...(event.payload ?? {}), spokeId },
      occurredAt: event.occurredAt ?? new Date().toISOString(),
    };
    await saveOutbox([...(await loadOutbox()), controlEvent].slice(-200));
    updateLinkState({ outboxDepth: (await loadOutbox()).length });
    await flushOutbox();
    return { ok: true, queued: true, eventId: controlEvent.id };
  }

  async function flushOutbox() {
    const pairing = await loadPairing();
    if (!pairing) {
      return { ingested: [], duplicates: [], nextCursor: undefined };
    }
    const outbox = await loadOutbox();
    updateLinkState({ outboxDepth: outbox.length });
    if (outbox.length === 0) {
      return { ingested: [], duplicates: [], nextCursor: pairing.syncCursor };
    }

    updateLinkState({ status: 'syncing' });
    const batch = outbox.slice(0, 25);
    const cursor = batch[batch.length - 1].id;
    const syncEndpoint = pairing.endpoints?.syncEvents;
    if (!syncEndpoint) {
      updateLinkState({ status: 'paired', lastError: 'Host does not advertise a signed Link event transport.' });
      return { ingested: [], duplicates: [], nextCursor: pairing.syncCursor };
    }
    const result = await hostJSON<XalletSyncEventBatchResult>(pairing.hostUrl, syncEndpoint, {
      sourceNodeId: pairing.nodeId,
      events: batch,
      cursor,
    });
    const sentIds = new Set(batch.map((event) => event.id));
    const remaining = outbox.filter((event) => !sentIds.has(event.id));
    await Promise.all([savePairing({ ...pairing, syncCursor: cursor }), saveOutbox(remaining)]);
    updateLinkState({
      status: 'paired',
      syncCursor: cursor,
      outboxDepth: remaining.length,
      lastSyncAt: new Date().toISOString(),
      lastError: undefined,
    });
    return result;
  }

  // The Link command queue is scoped to the exact approved context. This
  // browser Package translates the generic envelope into its own commands.
  async function pollBrowserInbox() {
    const pairing = await loadPairing();
    if (!pairing) return;
    const identity = await getOrCreateIdentity();
    const packageId = browserManagerId(detectBrowserPlatform());
    const contextId = await browserContextId(identity.nodeId, packageId);
    const occurredAt = new Date().toISOString();
    const input = {
      nodeId: identity.nodeId,
      contextId,
      occurredAt,
      signature: await signLinkPayload(
        xalletLinkCommandPollSigningPayload(identity.nodeId, contextId, occurredAt),
        identity,
      ),
    };
    const commandEndpoint = pairing.endpoints?.linkCommands ?? '/rpc/xallet.link.v1/commands';
    const response = await hostJSON<{ commands: BrowserInboxCommand[] }>(pairing.hostUrl, `${commandEndpoint}/poll`, input);
    for (const command of response.commands ?? []) {
      if (command.contextId !== contextId || new Date(command.expiresAt).getTime() < Date.now()) continue;
      const operation = command.payload?.command;
      const payload = command.payload?.payload ?? {};
      let result: unknown;
      let success = false;
      try {
        result = operation && xalletBrowserCommandCapability(operation) === command.capability
          ? await handleBrowserUseCommand({ type: 'BROWSER_USE_COMMAND', command: operation, payload })
          : { ok: false, error: 'Inbox command capability mismatch' };
        success = Boolean((result as { ok?: boolean })?.ok);
      } catch (error) {
        result = { ok: false, error: error instanceof Error ? error.message : String(error) };
      }
      const resultJson = JSON.stringify(result);
      const resultOccurredAt = new Date().toISOString();
      const digest = await sha256Hex(resultJson);
      await hostJSON(pairing.hostUrl, `${commandEndpoint}/results`, {
        nodeId: identity.nodeId,
        contextId,
        commandId: command.id,
        success,
        resultJson,
        occurredAt: resultOccurredAt,
        signature: await signLinkPayload(
          xalletLinkCommandResultSigningPayload(identity.nodeId, contextId, command.id, success, digest, resultOccurredAt),
          identity,
        ),
      });
    }
  }

  function buildNodeRecordInput(identity: LinkIdentity, entityId: string): XalletNodeRecordInput {
    return {
      nodeId: identity.nodeId,
      entityId,
      peerRole: 'link',
      placement: 'device',
      platform: detectBrowserPlatform(),
      capabilities: HUB_BROWSER_CAPABILITIES,
      publicKey: identity.publicKey,
      trustLevel: 'untrusted',
    };
  }

  async function getOrCreateIdentity(): Promise<LinkIdentity> {
    const stored = await browser.storage.local.get(IDENTITY_KEY);
    const existing = stored[IDENTITY_KEY] as LinkIdentity | undefined;
    if (existing?.nodeId && existing.publicKey && existing.privateKey) {
      return existing;
    }

    const keyPair = (await crypto.subtle.generateKey(
      { name: 'Ed25519' } as AlgorithmIdentifier,
      true,
      ['sign', 'verify'],
    )) as CryptoKeyPair;
    const publicKey = await crypto.subtle.exportKey('raw', keyPair.publicKey);
    const privateKey = await crypto.subtle.exportKey('pkcs8', keyPair.privateKey);
    const identity: LinkIdentity = {
      nodeId: `hub_${crypto.randomUUID().replace(/-/g, '').slice(0, 16)}`,
      publicKey: base64URL(publicKey),
      privateKey: base64URL(privateKey),
      createdAt: new Date().toISOString(),
    };
    await browser.storage.local.set({ [IDENTITY_KEY]: identity });
    return identity;
  }

  async function signPairingClaim(token: string, node: XalletNodeRecordInput, identity: LinkIdentity) {
    return signLinkPayload([
      'xallet-pairing-v2', token, node.nodeId ?? '', node.entityId, node.nodeKind ?? '', node.peerRole ?? '', node.parentNodeId ?? '', node.placement, node.platform, node.publicKey ?? '',
    ].join('\n'), identity);
  }

  async function signLinkPayload(payload: string, identity: LinkIdentity) {
    const privateKey = await crypto.subtle.importKey(
      'pkcs8',
      base64URLToBytes(identity.privateKey),
      { name: 'Ed25519' } as AlgorithmIdentifier,
      false,
      ['sign'],
    );
      const signature = await crypto.subtle.sign(
      { name: 'Ed25519' } as AlgorithmIdentifier,
      privateKey,
      new TextEncoder().encode(payload),
    );
    return base64URL(signature);
  }

  async function loadPairing(): Promise<LinkPairing | undefined> {
    const stored = await browser.storage.local.get(PAIRING_KEY);
    return stored[PAIRING_KEY] as LinkPairing | undefined;
  }

  async function savePairing(pairing: LinkPairing) {
    await browser.storage.local.set({ [PAIRING_KEY]: pairing });
  }

  async function loadOutbox(): Promise<XalletControlEvent[]> {
    const stored = await browser.storage.local.get(OUTBOX_KEY);
    return (stored[OUTBOX_KEY] as XalletControlEvent[] | undefined) ?? [];
  }

  async function saveOutbox(outbox: XalletControlEvent[]) {
    await browser.storage.local.set({ [OUTBOX_KEY]: outbox });
    updateLinkState({ outboxDepth: outbox.length });
  }

  async function hostJSON<T>(hostUrl: string, path: string, body?: unknown): Promise<T> {
    const response = await fetch(`${normalizeHostUrl(hostUrl)}${path}`, {
      method: body ? 'POST' : 'GET',
      headers: body ? { 'Content-Type': 'application/json' } : undefined,
      body: body ? JSON.stringify(body) : undefined,
    });
    if (!response.ok) {
      throw new Error(`host returned ${response.status}: ${await response.text()}`);
    }
    return response.json() as Promise<T>;
  }

  function finishBrowserCommand(command: BrowserUseCommand, result: unknown) {
    updateBrowserUseState({ status: `${command} complete`, lastResult: result });
    return result;
  }

  function updateBrowserUseState(next: Partial<BrowserUseState>) {
    runtimeState = { ...runtimeState, browserUse: { ...runtimeState.browserUse, ...next } };
    notifyRuntimeUpdate();
  }

  function appendBrowserHistory(line: string) {
    updateBrowserUseState({
      history: [...runtimeState.browserUse.history, line].slice(-100),
      status: 'Running command...',
    });
  }

  function updateLinkState(next: Partial<BrowserLinkNodeView>) {
    runtimeState = { ...runtimeState, linkNode: { ...runtimeState.linkNode, ...next } };
    notifyRuntimeUpdate();
  }

  function applyLinkError(message: string) {
    updateLinkState({
      status: runtimeState.linkNode.pairedNode ? 'paired' : 'offline',
      lastError: message,
    });
  }

  async function notifyRuntimeUpdate() {
    browser.runtime.sendMessage({ type: 'HUB_RUNTIME_STATE_UPDATED', payload: runtimeState }).catch(() => {});
    const tabs = await browser.tabs.query({});
    tabs.forEach((tab) => {
      if (tab.id) {
        browser.tabs.sendMessage(tab.id, { type: 'HUB_RUNTIME_STATE_UPDATED', payload: runtimeState }).catch(() => {});
      }
    });
  }

  function simplifyTab(tab: browser.tabs.Tab): BrowserTabView {
    return {
      id: tab.id,
      title: tab.title,
      url: tab.url,
    };
  }

  function isBrowserLinkMessage(message: unknown): message is BrowserLinkMessage {
    if (!message || typeof message !== 'object') {
      return false;
    }
    const type = (message as { type?: unknown }).type;
    return (
      type === 'XALLET_DISCOVER_HOST' ||
      type === 'XALLET_PAIR_HOST' ||
      type === 'XALLET_FLUSH_OUTBOX' ||
      type === 'XALLET_REFRESH_PEERS'
    );
  }

  function normalizeHostUrl(hostUrl: string) {
    return (hostUrl || DEFAULT_HOST_URL).trim().replace(/\/+$/, '');
  }

  function detectBrowserPlatform() {
    const userAgent = navigator.userAgent.toLowerCase();
    if (userAgent.includes('firefox')) return 'firefox';
    if (userAgent.includes('edg/')) return 'edge';
    if (userAgent.includes('safari') && !userAgent.includes('chrome')) return 'safari';
    return 'chrome';
  }

  function browserManagerId(browserName: string) {
    if (browserName === 'chrome') return 'package:manager/browser/google-chrome';
    if (browserName === 'edge') return 'package:manager/browser/microsoft-edge';
    return `package:manager/browser/${browserName}`;
  }

  async function browserContextId(nodeId: string, managerPackageId: string) {
    const digest = await sha256Hex(`xallet:browser-context/v1:${nodeId}:${managerPackageId}`);
    return `browser-context-${digest.slice(0, 24)}`;
  }

  async function sha256Hex(value: string) {
    const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(value));
    return Array.from(new Uint8Array(digest)).map((value) => value.toString(16).padStart(2, '0')).join('');
  }

  function base64URL(buffer: ArrayBuffer) {
    const bytes = new Uint8Array(buffer);
    let binary = '';
    for (const byte of bytes) {
      binary += String.fromCharCode(byte);
    }
    return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
  }

  function base64URLToBytes(value: string) {
    const normalized = value.replace(/-/g, '+').replace(/_/g, '/');
    const padded = normalized.padEnd(Math.ceil(normalized.length / 4) * 4, '=');
    const binary = atob(padded);
    const bytes = new Uint8Array(binary.length);
    for (let index = 0; index < binary.length; index += 1) {
      bytes[index] = binary.charCodeAt(index);
    }
    return bytes;
  }
});
