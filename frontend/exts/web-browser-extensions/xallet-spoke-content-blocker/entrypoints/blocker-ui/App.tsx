import React, { useState, useEffect } from 'react';
import './style.css';

type BlockerState = {
  enabled: boolean;
  totalBlocked: number;
  blockedToday: number;
  bypassDomains: string[];
  filterListsLoaded: boolean;
  filterListsUpdated: string | null;
  currentDomain: string | null;
};

function formatCount(n: number): string {
  if (n >= 1_000_000) return (n / 1_000_000).toFixed(1) + 'M';
  if (n >= 1_000) return (n / 1_000).toFixed(1) + 'K';
  return n.toString();
}

function timeAgo(iso: string | null): string {
  if (!iso) return 'Never';
  const diff = Date.now() - new Date(iso).getTime();
  const mins = Math.floor(diff / 60_000);
  if (mins < 1) return 'Just now';
  if (mins < 60) return `${mins}m ago`;
  const hrs = Math.floor(mins / 60);
  if (hrs < 24) return `${hrs}h ago`;
  return `${Math.floor(hrs / 24)}d ago`;
}

const App: React.FC = () => {
  const [state, setState] = useState<BlockerState>({
    enabled: true,
    totalBlocked: 0,
    blockedToday: 0,
    bypassDomains: [],
    filterListsLoaded: false,
    filterListsUpdated: null,
    currentDomain: null,
  });

  const [refreshing, setRefreshing] = useState(false);

  useEffect(() => {
    const listener = (message: { type: string; payload: BlockerState }) => {
      if (message.type === 'STATE_UPDATED') {
        setState(message.payload);
      }
    };
    browser.runtime.onMessage.addListener(listener);

    browser.runtime.sendMessage({ type: 'GET_SPOKE_STATE' }).then((s: BlockerState) => {
      if (s) setState(s);
    });

    return () => browser.runtime.onMessage.removeListener(listener);
  }, []);

  const toggleEnabled = () => {
    browser.runtime.sendMessage({ type: 'TOGGLE_ENABLED' });
  };

  const toggleBypass = () => {
    if (!state.currentDomain) return;
    browser.runtime.sendMessage({
      type: 'TOGGLE_DOMAIN_BYPASS',
      payload: { domain: state.currentDomain },
    });
  };

  const refreshLists = () => {
    setRefreshing(true);
    browser.runtime.sendMessage({ type: 'REFRESH_LISTS' });
    setTimeout(() => setRefreshing(false), 3000);
  };

  const isDomainBypassed =
    state.currentDomain !== null &&
    state.bypassDomains.includes(state.currentDomain);

  return (
    <div className="blocker-ui">
      {/* Header row: shield + master toggle */}
      <div className="header-row">
        <div className={`shield ${state.enabled ? 'active' : 'disabled'}`}>
          <svg viewBox="0 0 24 24" fill="currentColor" width="28" height="28">
            <path d="M12 1L3 5v6c0 5.25 3.75 10.15 9 11.25C17.25 21.15 21 16.25 21 11V5l-9-4z" />
          </svg>
        </div>
        <div className="header-text">
          <span className="header-title">Content Blocker</span>
          <span className={`status-badge ${state.enabled ? 'on' : 'off'}`}>
            {state.enabled ? 'Active' : 'Paused'}
          </span>
        </div>
        <button
          className={`toggle-btn ${state.enabled ? 'on' : 'off'}`}
          onClick={toggleEnabled}
          title={state.enabled ? 'Pause blocking' : 'Resume blocking'}
        >
          {state.enabled ? 'ON' : 'OFF'}
        </button>
      </div>

      {/* Stats panel */}
      <div className="stats-panel">
        <div className="stat-main">
          <span className={`count-large ${state.enabled ? '' : 'muted'}`}>
            {formatCount(state.blockedToday)}
          </span>
          <span className="count-label">blocked today</span>
        </div>
        <div className="stat-divider" />
        <div className="stat-secondary">
          <span className="count-total">{formatCount(state.totalBlocked)}</span>
          <span className="count-label">all time</span>
        </div>
      </div>

      {/* Current domain bypass */}
      <div className="domain-row">
        <div className="domain-info">
          <span className="domain-label">Current site</span>
          <span className="domain-name">{state.currentDomain || '—'}</span>
        </div>
        {state.currentDomain && (
          <button
            className={`bypass-btn ${isDomainBypassed ? 'bypassed' : ''}`}
            onClick={toggleBypass}
            title={isDomainBypassed ? 'Re-enable blocking for this site' : 'Bypass this site'}
          >
            {isDomainBypassed ? 'Bypassed' : 'Bypass'}
          </button>
        )}
      </div>

      {/* Bypass list */}
      {state.bypassDomains.length > 0 && (
        <div className="bypass-list">
          <span className="bypass-list-label">Whitelisted</span>
          <div className="bypass-chips">
            {state.bypassDomains.map((d) => (
              <span
                key={d}
                className="bypass-chip"
                title="Click to remove"
                onClick={() =>
                  browser.runtime.sendMessage({
                    type: 'TOGGLE_DOMAIN_BYPASS',
                    payload: { domain: d },
                  })
                }
              >
                {d} ×
              </span>
            ))}
          </div>
        </div>
      )}

      {/* Filter list status */}
      <div className="filter-status">
        <div className="filter-row">
          <span className={`filter-dot ${state.filterListsLoaded ? 'loaded' : 'loading'}`} />
          <span className="filter-text">
            {state.filterListsLoaded
              ? `uBlock + EasyList — updated ${timeAgo(state.filterListsUpdated)}`
              : 'Loading filter lists…'}
          </span>
        </div>
        <button
          className="refresh-btn"
          onClick={refreshLists}
          disabled={refreshing || !state.filterListsLoaded}
          title="Re-fetch filter lists"
        >
          {refreshing ? '…' : '↻'}
        </button>
      </div>
    </div>
  );
};

export default App;
