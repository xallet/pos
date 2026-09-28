import { XalletSpokeSDK } from '@xallet/browser-ext-sdk';

type PolicyKind = 'privacy' | 'terms' | 'cookies' | 'legal' | 'other';

type PolicyLink = {
  url: string;
  label: string;
  kind: PolicyKind;
};

type SiteRecord = {
  origin: string;
  hostname: string;
  title?: string;
  lastUrl: string;
  visitCount: number;
  firstVisitedAt: string;
  lastVisitedAt: string;
  policyLinks: PolicyLink[];
  policyStatus: 'discovered' | 'missing';
};

type PolicyIndexState = {
  status: string;
  totalSites: number;
  currentSite?: SiteRecord;
  recentSites: SiteRecord[];
  lastScanAt?: string;
};

type PageScanResult = {
  title: string;
  url: string;
  origin: string;
  hostname: string;
  policyLinks: PolicyLink[];
};

const STORAGE_KEY = 'xallet.policyIndex.sites';
const MAX_RECENT_SITES = 12;

export default defineBackground(() => {
  let currentState: PolicyIndexState = {
    status: 'Index ready',
    totalSites: 0,
    recentSites: [],
  };

  const sdk = new XalletSpokeSDK(
    'Policy Index',
    currentState,
    'entrypoints/policy-index-ui/index.html',
  );

  restoreState();

  browser.tabs.onActivated.addListener(({ tabId }) => {
    scanTabById(tabId).catch(() => {});
  });

  browser.tabs.onUpdated.addListener((tabId, changeInfo, tab) => {
    if (changeInfo.status === 'complete' && tab.url?.startsWith('http')) {
      scanTabById(tabId).catch(() => {});
    }
  });

  browser.runtime.onMessage.addListener((message, _sender, sendResponse) => {
    if (message.type === 'GET_SPOKE_STATE') {
      sendResponse(currentState);
      return true;
    }

    if (message.type === 'POLICY_INDEX_COMMAND') {
      handleCommand(message.command, message.payload)
        .then(sendResponse)
        .catch((error) => {
          const result = { ok: false, error: error instanceof Error ? error.message : String(error) };
          updateState({ status: result.error });
          sendResponse(result);
        });
      return true;
    }

    return false;
  });

  async function handleCommand(command: string, payload?: Record<string, unknown>) {
    switch (command) {
      case 'scan_active_tab':
        return scanActiveTab();
      case 'open_policy_page':
        return openPolicyPage(String(payload?.origin ?? currentState.currentSite?.origin ?? ''));
      case 'export_index':
        return { ok: true, sites: Object.values(await loadRecords()) };
      case 'clear_index':
        await browser.storage.local.remove(STORAGE_KEY);
        updateState({ status: 'Index cleared', totalSites: 0, currentSite: undefined, recentSites: [] });
        return { ok: true };
      default:
        return { ok: false, error: `Unsupported policy-index command: ${command}` };
    }
  }

  async function restoreState() {
    const records = await loadRecords();
    updateFromRecords(records, 'Index ready');
  }

  async function scanActiveTab() {
    const [tab] = await browser.tabs.query({ active: true, currentWindow: true });
    if (!tab?.id) {
      return { ok: false, error: 'No active tab available' };
    }

    return scanTabById(tab.id);
  }

  async function scanTabById(tabId: number) {
    const page = await scanPage(tabId);
    if (!page?.url?.startsWith('http')) {
      return { ok: false, error: 'Only http and https pages can be indexed.' };
    }

    const now = new Date().toISOString();
    const records = await loadRecords();
    const existing = records[page.origin];
    const record: SiteRecord = {
      origin: page.origin,
      hostname: page.hostname,
      title: page.title,
      lastUrl: page.url,
      visitCount: (existing?.visitCount ?? 0) + 1,
      firstVisitedAt: existing?.firstVisitedAt ?? now,
      lastVisitedAt: now,
      policyLinks: mergePolicyLinks(existing?.policyLinks ?? [], page.policyLinks),
      policyStatus: page.policyLinks.length > 0 || (existing?.policyLinks.length ?? 0) > 0 ? 'discovered' : 'missing',
    };

    records[page.origin] = record;
    await saveRecords(records);
    updateFromRecords(records, record.policyStatus === 'discovered' ? 'Policy page found' : 'No policy page found');
    return { ok: true, site: record };
  }

  async function scanPage(tabId: number): Promise<PageScanResult | null> {
    const extensionBrowser = browser as any;

    if (extensionBrowser.scripting?.executeScript) {
      const [result] = await extensionBrowser.scripting.executeScript({
        target: { tabId },
        func: collectPolicyPageData,
      });
      return result?.result ?? null;
    }

    if (extensionBrowser.tabs?.executeScript) {
      const [result] = await extensionBrowser.tabs.executeScript(tabId, {
        code: `(${collectPolicyPageData.toString()})()`,
      });
      return result ?? null;
    }

    throw new Error('This browser does not support page scanning from the extension.');
  }

  async function openPolicyPage(origin: string) {
    if (!origin) {
      return { ok: false, error: 'No site selected.' };
    }

    const records = await loadRecords();
    const record = records[origin];
    const link = record?.policyLinks[0];
    if (!link) {
      return { ok: false, error: 'No policy page is indexed for this site.' };
    }

    const tab = await browser.tabs.create({ url: link.url });
    return { ok: true, tabId: tab.id, url: link.url };
  }

  async function loadRecords(): Promise<Record<string, SiteRecord>> {
    const stored = await browser.storage.local.get(STORAGE_KEY);
    return (stored[STORAGE_KEY] as Record<string, SiteRecord> | undefined) ?? {};
  }

  async function saveRecords(records: Record<string, SiteRecord>) {
    await browser.storage.local.set({ [STORAGE_KEY]: records });
  }

  function updateFromRecords(records: Record<string, SiteRecord>, status: string) {
    const recentSites = Object.values(records)
      .sort((left, right) => right.lastVisitedAt.localeCompare(left.lastVisitedAt))
      .slice(0, MAX_RECENT_SITES);

    updateState({
      status,
      totalSites: Object.keys(records).length,
      currentSite: recentSites[0],
      recentSites,
      lastScanAt: new Date().toISOString(),
    });
  }

  function updateState(patch: Partial<PolicyIndexState>) {
    currentState = { ...currentState, ...patch };
    sdk.updateState(currentState);
    browser.runtime.sendMessage({ type: 'STATE_UPDATED', payload: currentState }).catch(() => {});
  }
});

function mergePolicyLinks(existing: PolicyLink[], next: PolicyLink[]) {
  const links = new Map<string, PolicyLink>();
  for (const link of [...next, ...existing]) {
    links.set(link.url, link);
  }
  return Array.from(links.values()).slice(0, 8);
}

function collectPolicyPageData(): PageScanResult {
  const keywords: Array<{ kind: PolicyKind; terms: string[] }> = [
    { kind: 'privacy', terms: ['privacy', 'privacy policy', 'privacy notice', 'data protection'] },
    { kind: 'terms', terms: ['terms', 'terms of service', 'terms of use', 'conditions'] },
    { kind: 'cookies', terms: ['cookie', 'cookies', 'cookie policy', 'cookie notice'] },
    { kind: 'legal', terms: ['legal', 'imprint', 'do not sell', 'ccpa', 'gdpr'] },
  ];

  const seen = new Set<string>();
  const policyLinks = Array.from(document.links)
    .map((link) => {
      const label = (link.textContent || link.getAttribute('aria-label') || link.title || '').trim();
      const href = link.href;
      const haystack = `${label} ${href}`.toLowerCase();
      const match = keywords.find((entry) => entry.terms.some((term) => haystack.includes(term)));
      if (!href || !match || seen.has(href)) {
        return null;
      }
      seen.add(href);
      return {
        url: href,
        label: label || match.kind,
        kind: match.kind,
      };
    })
    .filter(Boolean)
    .slice(0, 8) as PolicyLink[];

  return {
    title: document.title,
    url: location.href,
    origin: location.origin,
    hostname: location.hostname,
    policyLinks,
  };
}
