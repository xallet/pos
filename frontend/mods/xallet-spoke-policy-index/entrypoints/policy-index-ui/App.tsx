import React, { useEffect, useMemo, useState } from 'react';

type PolicyLink = {
  url: string;
  label: string;
  kind: string;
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

export default function App() {
  const [state, setState] = useState<PolicyIndexState>({
    status: 'Loading...',
    totalSites: 0,
    recentSites: [],
  });
  const [selectedOrigin, setSelectedOrigin] = useState<string>('');
  const selectedSite = useMemo(
    () => state.recentSites.find((site) => site.origin === selectedOrigin) ?? state.currentSite,
    [selectedOrigin, state.currentSite, state.recentSites],
  );

  useEffect(() => {
    const listener = (message: any) => {
      if (message.type === 'STATE_UPDATED') {
        setState(message.payload);
      }
    };

    browser.runtime.onMessage.addListener(listener);
    browser.runtime.sendMessage({ type: 'GET_SPOKE_STATE' }).then((nextState) => {
      if (nextState) setState(nextState);
    });

    return () => browser.runtime.onMessage.removeListener(listener);
  }, []);

  useEffect(() => {
    if (!selectedOrigin && state.currentSite) {
      setSelectedOrigin(state.currentSite.origin);
    }
  }, [selectedOrigin, state.currentSite]);

  return (
    <main className="policy-index">
      <header>
        <div>
          <h1>Policy Index</h1>
          <p>{state.totalSites} indexed sites</p>
        </div>
        <span>{state.status}</span>
      </header>

      <section className="actions">
        <button type="button" onClick={() => runCommand('scan_active_tab')}>
          Scan tab
        </button>
        <button type="button" onClick={() => runCommand('open_policy_page', { origin: selectedSite?.origin })}>
          Open policy
        </button>
        <button type="button" onClick={() => exportIndex()}>
          Export
        </button>
      </section>

      <section className="current-site">
        <div>
          <h2>{selectedSite?.hostname ?? 'No site selected'}</h2>
          <p>{selectedSite?.title ?? 'Visit a page to start building the index.'}</p>
        </div>
        {selectedSite && (
          <span className={selectedSite.policyStatus === 'discovered' ? 'status good' : 'status warn'}>
            {selectedSite.policyStatus}
          </span>
        )}
      </section>

      {selectedSite?.policyLinks.length ? (
        <section className="policy-links">
          {selectedSite.policyLinks.map((link) => (
            <a key={link.url} href={link.url} target="_blank" rel="noreferrer">
              <span>{link.kind}</span>
              <strong>{link.label}</strong>
            </a>
          ))}
        </section>
      ) : (
        <p className="empty">No policy page has been detected for the selected site.</p>
      )}

      <section className="site-list">
        <h2>Recent Sites</h2>
        {state.recentSites.map((site) => (
          <button
            key={site.origin}
            type="button"
            className={site.origin === selectedSite?.origin ? 'selected' : ''}
            onClick={() => setSelectedOrigin(site.origin)}
          >
            <span>{site.hostname}</span>
            <small>
              {site.visitCount} visits · {site.policyStatus}
            </small>
          </button>
        ))}
      </section>
    </main>
  );

  async function runCommand(command: string, payload?: Record<string, unknown>) {
    await browser.runtime.sendMessage({
      type: 'POLICY_INDEX_COMMAND',
      command,
      payload,
    });
  }

  async function exportIndex() {
    const result = await browser.runtime.sendMessage({
      type: 'POLICY_INDEX_COMMAND',
      command: 'export_index',
    });
    const sites = result?.sites ?? [];
    const dataUrl = `data:application/json;charset=utf-8,${encodeURIComponent(JSON.stringify(sites, null, 2))}`;
    await browser.tabs.create({ url: dataUrl });
  }
}
