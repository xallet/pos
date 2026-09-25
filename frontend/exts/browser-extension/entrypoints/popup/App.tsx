import React, { useEffect, useState } from 'react';
import type { XalletV1Connection } from '@xallet/runtime-core';

type HubRuntimeState = {
  linkNode: {
    status: 'initializing' | 'offline' | 'discovered' | 'paired' | 'syncing' | 'error';
    hostUrl: string;
    nodeId?: string;
    publicKey?: string;
    entityId?: string;
    outboxDepth: number;
    syncCursor?: string;
    lastSyncAt?: string;
    lastError?: string;
  };
  peers: XalletV1Connection[];
};

export default function App() {
  const [runtime, setRuntime] = useState<HubRuntimeState | null>(null);
  const [hostUrl, setHostUrl] = useState('http://127.0.0.1:8090');
  const [entityId, setEntityId] = useState('entity-local');
  const [pairingToken, setPairingToken] = useState('');
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    loadRuntime();
    refreshPeers();
    const listener = (message: any) => {
      if (message.type === 'HUB_RUNTIME_STATE_UPDATED') {
        setRuntime(message.payload);
        if (message.payload?.linkNode?.hostUrl) setHostUrl(message.payload.linkNode.hostUrl);
        if (message.payload?.linkNode?.entityId) setEntityId(message.payload.linkNode.entityId);
      }
    };
    browser.runtime.onMessage.addListener(listener);
    return () => browser.runtime.onMessage.removeListener(listener);
  }, []);

  const peers = runtime?.peers ?? [];
  const linkNode = runtime?.linkNode;

  return (
    <main className="hub-popup">
      <header>
        <div>
          <h1>Xallet</h1>
          <p>{linkNode?.nodeId ?? 'browser link node'}</p>
        </div>
        <span className={`status ${linkNode?.status ?? 'initializing'}`}>{linkNode?.status ?? 'initializing'}</span>
      </header>

      <section className="summary">
        <div>
          <span>Peers</span>
          <strong>{peers.length}</strong>
        </div>
        <div>
          <span>Outbox</span>
          <strong>{linkNode?.outboxDepth ?? 0}</strong>
        </div>
        <div>
          <span>Cursor</span>
          <strong>{linkNode?.syncCursor ? 'set' : 'none'}</strong>
        </div>
      </section>

      <section className="peers">
        <div className="section-heading">
          <h2>Peers</h2>
          <button type="button" onClick={refreshPeers} disabled={busy}>
            Refresh
          </button>
        </div>
        {peers.length === 0 ? (
          <p className="empty">No peers loaded yet.</p>
        ) : (
          peers.map((peer) => (
            <article key={peer.id} className="peer-row">
              <div>
                <strong>{peer.name}</strong>
                <span>
                  {peer.kind}
                  {peer.provider ? ` / ${peer.provider}` : ''}
                  {peer.computerId ? ` / ${peer.computerId}` : ''}
                </span>
              </div>
              <em>{peer.status}</em>
            </article>
          ))
        )}
      </section>

      <details className="pairing">
        <summary>Pair with desktop host</summary>
        <label>
          <span>Host</span>
          <input value={hostUrl} onChange={(event) => setHostUrl(event.target.value)} />
        </label>
        <label>
          <span>Entity</span>
          <input value={entityId} onChange={(event) => setEntityId(event.target.value)} />
        </label>
        <label>
          <span>Pairing token</span>
          <input value={pairingToken} onChange={(event) => setPairingToken(event.target.value)} />
        </label>
        <div className="actions">
          <button type="button" onClick={discoverHost} disabled={busy}>Discover</button>
          <button type="button" onClick={pairHost} disabled={busy || !pairingToken.trim()}>Pair</button>
          <button type="button" onClick={flushOutbox} disabled={busy || linkNode?.status !== 'paired'}>Flush</button>
        </div>
      </details>

      {linkNode?.lastError && <p className="error">{linkNode.lastError}</p>}
    </main>
  );

  async function loadRuntime() {
    const nextRuntime = await browser.runtime.sendMessage({ type: 'GET_HUB_RUNTIME_STATE' });
    if (nextRuntime) {
      setRuntime(nextRuntime);
      if (nextRuntime.linkNode?.hostUrl) setHostUrl(nextRuntime.linkNode.hostUrl);
      if (nextRuntime.linkNode?.entityId) setEntityId(nextRuntime.linkNode.entityId);
    }
  }

  async function discoverHost() {
    setBusy(true);
    try {
      await browser.runtime.sendMessage({ type: 'XALLET_DISCOVER_HOST', hostUrl });
      await loadRuntime();
    } finally {
      setBusy(false);
    }
  }

  async function pairHost() {
    setBusy(true);
    try {
      await browser.runtime.sendMessage({ type: 'XALLET_PAIR_HOST', hostUrl, entityId, token: pairingToken });
      setPairingToken('');
      await refreshPeers();
    } finally {
      setBusy(false);
    }
  }

  async function flushOutbox() {
    setBusy(true);
    try {
      await browser.runtime.sendMessage({ type: 'XALLET_FLUSH_OUTBOX' });
      await loadRuntime();
    } finally {
      setBusy(false);
    }
  }

  async function refreshPeers() {
    setBusy(true);
    try {
      await browser.runtime.sendMessage({ type: 'XALLET_REFRESH_PEERS' });
      await loadRuntime();
    } finally {
      setBusy(false);
    }
  }
}
