import { WebExtensionBlocker, Request } from '@cliqz/adblocker-webextension';
import { XalletSpokeSDK } from '@xallet/browser-ext-sdk';

type BlockerState = {
  enabled: boolean;
  totalBlocked: number;
  blockedToday: number;
  bypassDomains: string[];
  filterListsLoaded: boolean;
  filterListsUpdated: string | null;
  currentDomain: string | null;
};

export default defineBackground(async () => {
  console.log('[ContentBlocker] Spoke initializing...');

  const blockerBrowser = browser as unknown as Parameters<WebExtensionBlocker['enableBlockingInBrowser']>[0];

  let blocker: WebExtensionBlocker | null = null;

  let currentState: BlockerState = {
    enabled: true,
    totalBlocked: 0,
    blockedToday: 0,
    bypassDomains: [],
    filterListsLoaded: false,
    filterListsUpdated: null,
    currentDomain: null,
  };

  const sdk = new XalletSpokeSDK(
    'Content Blocker',
    currentState,
    'entrypoints/blocker-ui/index.html'
  );

  function updateInternalState(patch: Partial<BlockerState>) {
    currentState = { ...currentState, ...patch };
    sdk.updateState(currentState);
    browser.runtime.sendMessage({ type: 'STATE_UPDATED', payload: currentState }).catch(() => {});
  }

  // Restore persisted state from storage
  const stored = await browser.storage.local.get([
    'totalBlocked',
    'blockedToday',
    'lastReset',
    'bypassDomains',
    'enabled',
  ]);

  const today = new Date().toDateString();
  if (stored.lastReset !== today) {
    await browser.storage.local.set({ blockedToday: 0, lastReset: today });
    stored.blockedToday = 0;
  }

  currentState.totalBlocked = (stored.totalBlocked as number) || 0;
  currentState.blockedToday = (stored.blockedToday as number) || 0;
  currentState.bypassDomains = (stored.bypassDomains as string[]) || [];
  currentState.enabled = stored.enabled !== undefined ? (stored.enabled as boolean) : true;

  // Debounced block counter — batches storage writes
  let pendingBlocks = 0;
  let flushTimer: ReturnType<typeof setTimeout> | null = null;

  function recordBlock() {
    pendingBlocks++;
    if (flushTimer) return;
    flushTimer = setTimeout(() => {
      flushTimer = null;
      const batch = pendingBlocks;
      pendingBlocks = 0;
      const newTotal = currentState.totalBlocked + batch;
      const newToday = currentState.blockedToday + batch;
      browser.storage.local.set({ totalBlocked: newTotal, blockedToday: newToday });
      updateInternalState({ totalBlocked: newTotal, blockedToday: newToday });
    }, 800);
  }

  // Track the active tab's domain so the UI can offer a per-site bypass toggle
  async function updateCurrentDomain(targetTabId?: number) {
    try {
      const tabs = await browser.tabs.query({ active: true, currentWindow: true });
      const tab = targetTabId ? tabs.find((t) => t.id === targetTabId) ?? tabs[0] : tabs[0];
      if (tab?.url && tab.url.startsWith('http')) {
        const domain = new URL(tab.url).hostname;
        if (domain !== currentState.currentDomain) {
          updateInternalState({ currentDomain: domain });
        }
      }
    } catch {}
  }

  browser.tabs.onActivated.addListener(({ tabId }) => updateCurrentDomain(tabId));
  browser.tabs.onUpdated.addListener((tabId, info) => {
    if (info.status === 'complete') updateCurrentDomain(tabId);
  });

  // Initialize uBlock Origin filter engine via @cliqz/adblocker-webextension.
  // On first run this fetches pre-built EasyList + uBlock filters (~5 MB) from
  // the Cliqz/Ghostery CDN and caches the serialized binary in local storage so
  // subsequent startups are instant (<100 ms deserialization).
  async function initBlocker() {
    try {
      updateInternalState({ filterListsLoaded: false });

      const cached = await browser.storage.local.get(['blockerEngineCache', 'blockerCacheDate']);

      // Use cached engine if it was built today — rebuilding daily picks up fresh lists
      if (cached.blockerEngineCache && cached.blockerCacheDate === today) {
        try {
          const bytes = new Uint8Array(cached.blockerEngineCache as number[]);
          blocker = WebExtensionBlocker.deserialize(bytes);
          console.log('[ContentBlocker] Loaded from cache');
        } catch {
          blocker = null;
        }
      }

      if (!blocker) {
        console.log('[ContentBlocker] Fetching uBlock Origin filter lists...');
        blocker = await WebExtensionBlocker.fromPrebuiltAdsAndTracking(fetch);

        // Persist serialized engine so service worker restarts are cheap
        const serialized = blocker.serialize();
        await browser.storage.local.set({
          blockerEngineCache: Array.from(serialized),
          blockerCacheDate: today,
        });
        console.log('[ContentBlocker] Filter lists loaded and cached');
      }

      if (currentState.enabled) {
        blocker.enableBlockingInBrowser(blockerBrowser);
      }

      updateInternalState({
        filterListsLoaded: true,
        filterListsUpdated: new Date().toISOString(),
      });
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      console.error('[ContentBlocker] Init failed:', msg);
    }
  }

  // Observe (non-blocking) webRequest events to count what the DNR engine blocks.
  // The actual cancellation is handled by WebExtensionBlocker's declarativeNetRequest
  // rules — this listener only reads and counts for stats.
  browser.webRequest.onBeforeRequest.addListener(
    (details) => {
      if (!blocker || !currentState.enabled) return;
      if (!details.url.startsWith('http')) return;

      try {
        const hostname = new URL(details.url).hostname;
        if (
          currentState.bypassDomains.some(
            (d) => hostname === d || hostname.endsWith('.' + d)
          )
        ) {
          return;
        }

        const request = Request.fromRawDetails({
          url: details.url,
          type: details.type as Parameters<typeof Request.fromRawDetails>[0]['type'],
          // initiator is not part of the WXT OnBeforeRequestDetails type surface
          sourceUrl: (details as { initiator?: string }).initiator ?? details.documentUrl ?? '',
        });

        const { match } = blocker.match(request);
        if (match) recordBlock();
      } catch {}
    },
    { urls: ['<all_urls>'] }
    // Note: no 'blocking' flag — purely observational for stats
  );

  browser.runtime.onMessage.addListener((message, _sender, sendResponse) => {
    if (message.type === 'GET_SPOKE_STATE') {
      sendResponse(currentState);
      return true;
    }

    if (message.type === 'TOGGLE_ENABLED') {
      const enabled = !currentState.enabled;
      browser.storage.local.set({ enabled });

      if (blocker) {
        if (enabled) blocker.enableBlockingInBrowser(blockerBrowser);
        else blocker.disableBlockingInBrowser(blockerBrowser);
      }

      updateInternalState({ enabled });
      sendResponse({ enabled });
      return true;
    }

    if (message.type === 'TOGGLE_DOMAIN_BYPASS') {
      const domain = message.payload.domain as string;
      const bypassDomains = currentState.bypassDomains.includes(domain)
        ? currentState.bypassDomains.filter((d) => d !== domain)
        : [...currentState.bypassDomains, domain];

      browser.storage.local.set({ bypassDomains });
      updateInternalState({ bypassDomains });
      sendResponse({ bypassDomains });
      return true;
    }

    if (message.type === 'REFRESH_LISTS') {
      // Force re-fetch filter lists by clearing the cache
      browser.storage.local.remove(['blockerEngineCache', 'blockerCacheDate']).then(() => {
        if (blocker) {
          blocker.disableBlockingInBrowser(blockerBrowser);
          blocker = null;
        }
        initBlocker();
      });
      sendResponse({ status: 'refreshing' });
      return true;
    }

    return true;
  });

  updateCurrentDomain();
  initBlocker();
});
