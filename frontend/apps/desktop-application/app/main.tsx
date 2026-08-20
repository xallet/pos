import React, { useEffect, useMemo, useState } from 'react';
import { createRoot } from 'react-dom/client';
import type {
  XalletChannelEvent,
  XalletControlEvent,
  XalletLocalNodeIdentity,
  XalletNodePeer,
  XalletNodeRecord,
  XalletNearbySnapshot,
  XalletNearbySession,
  XalletNearbyPeer,
  XalletNearbyFile,
  XalletPairingToken,
} from '@xallet/runtime-core';
import './styles.css';
import { RoutingConsole } from './RoutingConsole';
import { MainPeerHome } from './MainPeerHome';
import {
  callNative,
  nativeApp,
  type BrowserLinksState,
  type DesktopProfile,
  type DesktopService,
  type DesktopTarget,
} from './desktopBridge';

type ActiveView = 'home' | 'adapters' | 'routing' | 'nearby' | 'nodes' | 'targets' | 'events' | 'logs' | 'browser';

function peerName(peer: XalletNodePeer) {
  if (peer.peerId.startsWith('desktop-link-')) return 'Xallet Desktop';
  if (peer.peerRole === 'main') return 'xalletd';
  return peer.peerId;
}

function App() {
  const [services, setServices] = useState<DesktopService[]>([]);
  const [events, setEvents] = useState<XalletChannelEvent[]>([]);
  const [identity, setIdentity] = useState<XalletLocalNodeIdentity | null>(null);
  const [nodes, setNodes] = useState<XalletNodeRecord[]>([]);
  const [syncEvents, setSyncEvents] = useState<XalletControlEvent[]>([]);
  const [selectedId, setSelectedId] = useState('');
  const [activeView, setActiveView] = useState<ActiveView>('home');
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [notice, setNotice] = useState('');
  const [gatewayStatus, setGatewayStatus] = useState('');
  const [eventNotice, setEventNotice] = useState('');
  const [nodeNotice, setNodeNotice] = useState('');
  const [pairingEntity, setPairingEntity] = useState('entity-local');
  const [pairingRole, setPairingRole] = useState('link');
  const [pairingToken, setPairingToken] = useState<XalletPairingToken | null>(null);
  const [nearby, setNearby] = useState<XalletNearbySnapshot | null>(null);
  const [nearbyNotice, setNearbyNotice] = useState('');
  const [nearbyQR, setNearbyQR] = useState('');
  const [browserLinks, setBrowserLinks] = useState<BrowserLinksState | null>(null);
  const [browserNotice, setBrowserNotice] = useState('');
  const [profile, setProfile] = useState<DesktopProfile | null>(null);

  const selected = useMemo(
    () => services.find((service) => service.id === selectedId) ?? services[0],
    [selectedId, services],
  );

  useEffect(() => {
    let disposed = false;
    let retries = 0;
    let retryTimer: number | undefined;

    const refreshGatewayStatus = async () => {
      const ready = await loadGatewayStatus();
      if (disposed || ready || retries >= 15) return;
      retries += 1;
      retryTimer = window.setTimeout(() => {
        void refreshGatewayStatus();
      }, 1000);
    };

    void refreshGatewayStatus();
    loadProfile();
    return () => {
      disposed = true;
      if (retryTimer !== undefined) window.clearTimeout(retryTimer);
    };
  }, []);

  useEffect(() => {
    if (!nearby?.session?.id || ['closed', 'expired'].includes(nearby.session.state)) return;
    const timer = window.setInterval(loadNearby, 2000);
    return () => window.clearInterval(timer);
  }, [nearby?.session?.id, nearby?.session?.state]);

  async function startNearby() {
    const app = nativeApp();
    if (!app?.StartNearbySession || !app.NearbyQRCode) {
      setNearbyNotice('Run through Tauri to start nearby sharing.');
      return;
    }
    setBusyKey('nearby:start'); setNearbyNotice('');
    try {
      const session = await app.StartNearbySession();
      setNearby({ session, peers: [], files: [], candidates: [] });
      setNearbyQR(session.addresses[0] ? await app.NearbyQRCode(session.addresses[0]) : '');
    } catch (error) { setNearbyNotice(error instanceof Error ? error.message : 'Could not start nearby sharing.'); }
    finally { setBusyKey(null); }
  }

  async function loadNearby() {
    const app = nativeApp(); if (!app?.GetNearbySnapshot) return;
    try { setNearby(await app.GetNearbySnapshot()); } catch (error) { setNearbyNotice(error instanceof Error ? error.message : 'Could not refresh nearby sharing.'); }
  }

  async function stopNearby() {
    const app = nativeApp(); if (!app?.StopNearbySession) return;
    setBusyKey('nearby:stop');
    try { await app.StopNearbySession(); await loadNearby(); setNearbyQR(''); } catch (error) { setNearbyNotice(error instanceof Error ? error.message : 'Could not stop nearby sharing.'); }
    finally { setBusyKey(null); }
  }

  async function approveNearby(peerId: string, approve: boolean) {
    const app = nativeApp(); if (!app?.ApproveNearbyPeer) return;
    setBusyKey(`nearby:${peerId}`);
    try { await app.ApproveNearbyPeer(peerId, approve); await loadNearby(); } catch (error) { setNearbyNotice(error instanceof Error ? error.message : 'Could not update nearby peer.'); }
    finally { setBusyKey(null); }
  }

  async function selectNearbyFiles() {
    const app = nativeApp(); if (!app?.SelectNearbyFiles) return;
    setBusyKey('nearby:files');
    try { await app.SelectNearbyFiles(); await loadNearby(); } catch (error) { setNearbyNotice(error instanceof Error ? error.message : 'Could not share files.'); }
    finally { setBusyKey(null); }
  }

  async function loadBrowserLinks() {
    const app = nativeApp();
    if (!app?.GetBrowserLinks) {
      setBrowserNotice('Preview mode: Tauri bridge is unavailable.');
      return;
    }
    setBrowserNotice('');
    try {
      setBrowserLinks(await app.GetBrowserLinks());
    } catch (error) {
      setBrowserNotice(error instanceof Error ? error.message : 'Failed to load browser links.');
    }
  }

  async function revealBrowserPath(path: string) {
    const app = nativeApp();
    if (!app?.OpenBrowserPath) return;
    try {
      await app.OpenBrowserPath(path);
    } catch (error) {
      setBrowserNotice(error instanceof Error ? error.message : 'Could not open that path.');
    }
  }

  async function launchBrowserExtension(browser: BrowserLinksState['browsers'][number]) {
    const app = nativeApp();
    if (!app?.LaunchBrowserExtension) return;
    setBusyKey(`launch:${browser.id}`);
    try {
      await app.LaunchBrowserExtension(browser.id);
    } catch (error) {
      setBrowserNotice(error instanceof Error ? error.message : 'Could not launch the extension.');
    } finally {
      setBusyKey(null);
    }
  }

  async function saveBrowserExtension(extension: BrowserLinksState['extensions'][number]) {
    const app = nativeApp();
    if (!app?.ExportBrowserExtension) {
      setBrowserNotice('Run through the Xallet desktop app to save an extension.');
      return;
    }
    setBusyKey(`extension:save:${extension.id}:${extension.browser}`);
    try {
      const path = await app.ExportBrowserExtension(extension.id, extension.browser);
      setBrowserNotice(`${extension.name} was saved to ${path}. Keep that folder in place while the browser uses it.`);
    } catch (error) {
      setBrowserNotice(error instanceof Error ? error.message : 'Could not save that extension.');
    } finally {
      setBusyKey(null);
    }
  }

  async function loadServices() {
    const app = nativeApp();
    if (!app?.GetServices) {
      setNotice('Preview mode: Tauri bridge is unavailable. Run through Tauri to load registry services.');
      return;
    }

    try {
      const next = await app.GetServices();
      setServices(next);
      setSelectedId((current) => current || next[0]?.id || '');
      setNotice('');
    } catch (error) {
      setNotice(error instanceof Error ? error.message : 'Failed to load services.');
    }
  }

  function replaceService(next: DesktopService) {
    setServices((current) => current.map((service) => (service.id === next.id ? next : service)));
  }

  async function loadGatewayStatus(): Promise<boolean> {
    const app = nativeApp();
    if (!app?.GetGatewayStatus) {
      return false;
    }
    try {
      const status = await app.GetGatewayStatus();
      setGatewayStatus(status);
      return status.startsWith('gateway listening on ');
    } catch {
      setGatewayStatus('');
      return false;
    }
  }

  async function loadProfile() {
    const app = nativeApp();
    if (!app?.GetDesktopProfile) return;
    try {
      setProfile(await app.GetDesktopProfile());
    } catch {
      setProfile(null);
    }
  }

  async function runTarget(serviceId: string, targetId: string) {
    const key = `${serviceId}:${targetId}`;
    setBusyKey(key);
    setNotice('');
    try {
      const next = await callNative<DesktopService>('RunTarget', serviceId, targetId);
      replaceService(next);
      setSelectedId(serviceId);
    } catch (error) {
      setNotice(error instanceof Error ? error.message : 'Target action failed.');
    } finally {
      setBusyKey(null);
    }
  }

  async function stopLocal(serviceId: string) {
    setBusyKey(`${serviceId}:stop`);
    setNotice('');
    try {
      const next = await callNative<DesktopService>('StopLocal', serviceId);
      replaceService(next);
      setSelectedId(serviceId);
    } catch (error) {
      setNotice(error instanceof Error ? error.message : 'Stop failed.');
    } finally {
      setBusyKey(null);
    }
  }

  async function refreshLogs() {
    if (!selected) return;
    setActiveView('logs');
    setBusyKey(`${selected.id}:logs`);
    setNotice('');
    try {
      const next = await callNative<DesktopService>('RefreshLogs', selected.id);
      replaceService(next);
    } catch (error) {
      setNotice(error instanceof Error ? error.message : 'Failed to refresh logs.');
    } finally {
      setBusyKey(null);
    }
  }

  async function loadEvents() {
    setEventNotice('');
    try {
      const response = await fetch('http://localhost:8090/api/events?limit=50');
      if (!response.ok) {
        throw new Error(`xalletd returned ${response.status}`);
      }
      const payload = (await response.json()) as { events?: XalletChannelEvent[] };
      setEvents(payload.events ?? []);
    } catch (error) {
      setEventNotice(
        error instanceof Error
          ? `Event stream unavailable: ${error.message}`
          : 'Event stream unavailable.',
      );
    }
  }

  async function loadNodes() {
    const app = nativeApp();
    if (!app?.GetNodeIdentity || !app?.GetNodes || !app?.GetSyncEvents) {
      setNodeNotice('Preview mode: Tauri bridge is unavailable. Run through Tauri to manage nodes.');
      return;
    }
    setNodeNotice('');
    try {
      const [nextIdentity, nextNodes, nextSyncEvents] = await Promise.all([
        app.GetNodeIdentity(),
        app.GetNodes(),
        app.GetSyncEvents(),
      ]);
      setIdentity(nextIdentity);
      setNodes(nextNodes);
      setSyncEvents(nextSyncEvents);
    } catch (error) {
      setNodeNotice(error instanceof Error ? error.message : 'Failed to load node state.');
    }
  }

  async function createPairingToken() {
    const app = nativeApp();
    if (!app?.CreatePairingToken) {
      setNodeNotice('Tauri bridge is unavailable.');
      return;
    }
    setBusyKey('nodes:pairing-token');
    setNodeNotice('');
    try {
      const token = await app.CreatePairingToken(pairingEntity, pairingRole);
      setPairingToken(token);
      await loadNodes();
    } catch (error) {
      setNodeNotice(error instanceof Error ? error.message : 'Failed to create pairing token.');
    } finally {
      setBusyKey(null);
    }
  }

  async function ingestSampleEvent() {
    setBusyKey('events:sample');
    setEventNotice('');
    try {
      const response = await fetch('http://localhost:8090/api/adapters/telegram-headless/events', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          provider: 'telegram',
          providerAccountId: 'bot:local',
          channelId: 'demo-chat',
          channelName: 'Demo chat',
          senderId: 'demo-user',
          senderName: 'Demo sender',
          eventType: 'message',
          text: 'Demo inbound chat event received by Xallet.',
          payload: {
            source: 'desktop-console',
          },
        }),
      });
      if (!response.ok) {
        throw new Error(`xalletd returned ${response.status}`);
      }
      await loadEvents();
    } catch (error) {
      setEventNotice(error instanceof Error ? error.message : 'Failed to ingest sample event.');
    } finally {
      setBusyKey(null);
    }
  }

  return (
    <main className="shell">
      <aside className="sidebar">
        <div className="brand">
          <span className="brand-mark">X</span>
          <div>
            <h1>Xallet</h1>
            <p>Main peer control</p>
          </div>
        </div>
        <nav>
          <button className={activeView === 'home' ? 'active' : ''} type="button" onClick={() => setActiveView('home')}>
            Home
          </button>
          <button className={activeView === 'adapters' ? 'active' : ''} type="button" onClick={() => { setActiveView('adapters'); loadServices(); }}>
            Adapters
          </button>
          <button className={activeView === 'routing' ? 'active' : ''} type="button" onClick={() => { setActiveView('routing'); loadNodes(); }}>
            Router
          </button>
          <button className={activeView === 'nearby' ? 'active' : ''} type="button" onClick={() => { setActiveView('nearby'); loadNearby(); }}>
            Nearby
          </button>
          <button className={activeView === 'nodes' ? 'active' : ''} type="button" onClick={() => { setActiveView('nodes'); loadNodes(); }}>
            Nodes
          </button>
          <button className={activeView === 'targets' ? 'active' : ''} type="button" onClick={() => { setActiveView('targets'); loadServices(); }}>
            Targets
          </button>
          <button className={activeView === 'events' ? 'active' : ''} type="button" onClick={() => { setActiveView('events'); loadEvents(); }}>
            Events
          </button>
          <button className={activeView === 'logs' ? 'active' : ''} type="button" onClick={() => setActiveView('logs')}>
            Logs
          </button>
          <button className={activeView === 'browser' ? 'active' : ''} type="button" onClick={() => { setActiveView('browser'); loadBrowserLinks(); }}>
            Browser
          </button>
        </nav>
      </aside>

      <section className="content">
        <header className="topbar">
          <div>
            <p className="eyebrow">{activeView === 'home' ? 'Main peer control' : 'Advanced tools'}</p>
            <h2>{activeView === 'home' ? 'A private control space for the life happening on this computer.' : 'Inspect local runtimes, routing, connections, and diagnostics.'}</h2>
            {gatewayStatus && <p className="gateway-status">{gatewayStatus}</p>}
            {profile && (
              <p className="gateway-status">
                <span className="node-pill node-role-link">{profile.peerRole} peer</span>{' '}
                <span className="profile-features">{profile.features}</span>
              </p>
            )}
          </div>
          <div className="topbar-actions">
            {activeView !== 'home' && <button type="button" onClick={loadServices} disabled={busyKey !== null}>Refresh</button>}
            <button
              type="button"
              onClick={() => {
                setActiveView('events');
                loadEvents();
              }}
              disabled={busyKey !== null}
            >
              Events
            </button>
            <button
              type="button"
              onClick={() => {
                setActiveView('nodes');
                loadNodes();
              }}
              disabled={busyKey !== null}
            >
              Nodes
            </button>
            <button type="button" onClick={refreshLogs} disabled={busyKey !== null || !selected}>
              Logs
            </button>
          </div>
        </header>

        {notice && <div className="notice">{notice}</div>}

        {activeView === 'home' && (
          <MainPeerHome
            onOpenBrowser={() => { setActiveView('browser'); loadBrowserLinks(); }}
          />
        )}

        {activeView === 'adapters' && (
          <section className="pocket-grid" aria-label="Adapters and runtimes">
            {services.map((service) => (
              <article
                className={`pocket-card ${service.id === selected?.id ? 'selected' : ''}`}
                key={service.id}
                onClick={() => setSelectedId(service.id)}
              >
                <div className="pocket-header">
                  <div>
                    <p className="category">{service.category}</p>
                    <h3>{service.name}</h3>
                  </div>
                  <span className={`status ${service.status}`}>{service.status}</span>
                </div>
                <p className="summary">{service.summary}</p>
                <p className="message">{service.message}</p>

                <div className="target-list">
                  {service.targets.map((target) => {
                    const key = `${service.id}:${target.id}`;
                    return (
                      <div className={`target ${target.supported ? '' : 'unsupported'}`} key={target.id}>
                        <div>
                          <strong>{target.name}</strong>
                          <span>{target.message}</span>
                        </div>
                        <code>{target.command}</code>
                        <button
                          type="button"
                          disabled={!target.supported || busyKey !== null}
                          onClick={(event) => {
                            event.stopPropagation();
                            runTarget(service.id, target.id);
                          }}
                        >
                          {busyKey === key ? 'Running...' : actionLabel(target)}
                        </button>
                      </div>
                    );
                  })}
                </div>

                {service.ports.length > 0 && (
                  <div className="ports">
                    {service.ports.map((port) => (
                      <a key={`${service.id}-${port.port}`} href={`${port.protocol}://localhost:${port.port}`}>
                        {port.name} :{port.port}
                      </a>
                    ))}
                  </div>
                )}

                {service.targets.some((target) => target.id === 'local' && target.driver === 'oci') && (
                  <div className="card-actions">
                    <button
                      type="button"
                      disabled={busyKey !== null || service.status === 'stopped'}
                      onClick={(event) => {
                        event.stopPropagation();
                        stopLocal(service.id);
                      }}
                    >
                      Stop local
                    </button>
                  </div>
                )}
              </article>
            ))}
          </section>
        )}

        {activeView === 'targets' && (
          <section className="targets-panel" aria-label="Runner targets">
            <div className="panel-header">
              <div>
                <p className="eyebrow">Runners</p>
                <h3>Available targets</h3>
              </div>
            </div>
            <div className="target-list expanded">
              {services.flatMap((service) =>
                service.targets.map((target) => {
                  const key = `${service.id}:${target.id}`;
                  return (
                    <div className={`target ${target.supported ? '' : 'unsupported'}`} key={key}>
                      <div>
                        <strong>{service.name} / {target.name}</strong>
                        <span>{target.message}</span>
                      </div>
                      <code>{target.command}</code>
                      <button
                        type="button"
                        disabled={!target.supported || busyKey !== null}
                        onClick={() => runTarget(service.id, target.id)}
                      >
                        {busyKey === key ? 'Running...' : actionLabel(target)}
                      </button>
                    </div>
                  );
                }),
              )}
            </div>
          </section>
        )}

        {activeView === 'routing' && <RoutingConsole nodes={nodes} />}

        {activeView === 'nodes' && (
          <section className="nodes-panel" aria-label="Node console">
            <div className="panel-header">
              <div>
                <p className="eyebrow">Node graph</p>
                <h3>Identity, pairing, and sync state</h3>
              </div>
              <div className="panel-actions">
                <button type="button" onClick={loadNodes} disabled={busyKey !== null}>
                  Refresh
                </button>
              </div>
            </div>
            {nodeNotice && <div className="panel-notice">{nodeNotice}</div>}

            <div className="node-layout">
              <section className="node-section">
                <div className="section-heading">
                  <p className="eyebrow">Local identity</p>
                  <h4>{identity?.nodeId || 'Unavailable'}</h4>
                </div>
                <dl className="node-kv">
                  <div>
                    <dt>Public key</dt>
                    <dd><code>{identity?.publicKey || 'not loaded'}</code></dd>
                  </div>
                  <div>
                    <dt>Created</dt>
                    <dd>{identity ? formatDate(identity.createdAt) : 'not loaded'}</dd>
                  </div>
                </dl>
              </section>

              <section className="node-section">
                <div className="section-heading">
                  <p className="eyebrow">Pairing</p>
                  <h4>Create token</h4>
                </div>
                <div className="pairing-form">
                  <label>
                    <span>Entity</span>
                    <input value={pairingEntity} onChange={(event) => setPairingEntity(event.target.value)} />
                  </label>
                  <label>
                    <span>Peer type</span>
                    <select value={pairingRole} onChange={(event) => setPairingRole(event.target.value)}>
                      <option value="link">link</option>
                      <option value="sync">sync</option>
                      <option value="main">main</option>
                    </select>
                  </label>
                  <button type="button" onClick={createPairingToken} disabled={busyKey !== null}>
                    {busyKey === 'nodes:pairing-token' ? 'Creating...' : 'Create token'}
                  </button>
                </div>
                {pairingToken && (
                  <div className="token-box">
                    <span>Token</span>
                    <code>{pairingToken.token}</code>
                    <small>Expires {formatDate(pairingToken.expiresAt)}</small>
                  </div>
                )}
              </section>
            </div>

            <section className="node-section">
              <div className="section-heading">
                <p className="eyebrow">Registered nodes</p>
                <h4>{nodes.length} node{nodes.length === 1 ? '' : 's'}</h4>
              </div>
              <div className="node-table">
                {nodes.length === 0 && <p className="empty-state">No nodes registered yet.</p>}
                {nodes.map((node) => (
                    <article className="node-group-row" key={node.nodeId}>
                      <div className="node-group-summary">
                        <div>
                          <strong>{node.nodeId}</strong>
                          <span>{node.platform} / {node.placement}</span>
                        </div>
                        <span className="node-pill">{node.nodeKind || 'node'}</span>
                        <span className={`node-pill trust-${node.trustLevel}`}>{node.trustLevel}</span>
                        <span>{node.peers.length} peer{node.peers.length === 1 ? '' : 's'}</span>
                        <span>{formatDate(node.lastSeen)}</span>
                      </div>
                      <div className="node-peer-list" aria-label={`Peers on ${node.nodeId}`}>
                        {node.peers.map((peer) => (
                          <div className="node-peer-row" key={peer.peerId}>
                            <div><strong>{peerName(peer)}</strong><span>{peer.peerId}</span></div>
                            <span className="node-pill">{peer.peerRole} peer</span>
                            <span>{formatDate(peer.lastSeen)}</span>
                            <div className="node-capabilities">
                              {peer.capabilities.slice(0, 4).map((capability) => <code key={capability}>{capability}</code>)}
                              {peer.capabilities.length > 4 && <code>+{peer.capabilities.length - 4}</code>}
                            </div>
                          </div>
                        ))}
                      </div>
                    </article>
                ))}
              </div>
            </section>

            <section className="node-section">
              <div className="section-heading">
                <p className="eyebrow">Control log</p>
                <h4>{syncEvents.length} events</h4>
              </div>
              <div className="sync-event-list">
                {syncEvents.length === 0 && <p className="empty-state">No sync control events recorded yet.</p>}
                {syncEvents.map((event) => (
                  <article className="sync-event-row" key={event.id}>
                    <div>
                      <strong>{event.kind}</strong>
                      <span>{event.nodeId || event.sourceNodeId || 'local'}</span>
                    </div>
                    <code>{event.id}</code>
                    <span>{event.sourceEventId || 'local event'}</span>
                    <span>{formatDate(event.occurredAt)}</span>
                    {syncEventPreview(event) && <p className="sync-event-preview">{syncEventPreview(event)}</p>}
                  </article>
                ))}
              </div>
            </section>
          </section>
        )}

        {activeView === 'nearby' && (
          <section className="nodes-panel nearby-panel" aria-label="Nearby sharing">
            <div className="panel-header">
              <div><p className="eyebrow">Quick share</p><h3>Nearby file sharing</h3></div>
              <div className="panel-actions">
                {nearby?.session?.id && !['closed', 'expired'].includes(nearby.session.state) ? (
                  <button type="button" onClick={stopNearby} disabled={busyKey !== null}>{busyKey === 'nearby:stop' ? 'Stopping…' : 'Stop session'}</button>
                ) : (
                  <button type="button" onClick={startNearby} disabled={busyKey !== null}>{busyKey === 'nearby:start' ? 'Starting…' : 'Start session'}</button>
                )}
              </div>
            </div>
            {nearbyNotice && <div className="panel-notice">{nearbyNotice}</div>}
            {!nearby?.session?.id && <p className="empty-state">Start a temporary session to share files with a phone or another computer on this network.</p>}
            {nearby?.session?.id && (
              <>
                <div className="nearby-connect">
                  <section className="node-section nearby-qr">
                    {nearbyQR ? <img src={nearbyQR} alt="Scan to join this nearby session" /> : <div className="qr-placeholder">QR</div>}
                    <div><p className="eyebrow">Connection code</p><strong className="nearby-code">{nearby.session.code}</strong><p>Scan with a phone or open the local link below.</p></div>
                  </section>
                  <section className="node-section">
                    <div className="section-heading"><p className="eyebrow">Session</p><h4>{nearby.session.state}</h4></div>
                    <dl className="node-kv"><div><dt>Expires</dt><dd>{formatDate(nearby.session.connectedUntil || nearby.session.expiresAt)}</dd></div><div><dt>Limits</dt><dd>{formatBytes(nearby.session.limits.maxFileBytes)} per file</dd></div></dl>
                    <div className="nearby-addresses">{nearby.session.addresses.map((address) => <code key={address}>{address}</code>)}</div>
                  </section>
                </div>
                <section className="node-section">
                  <div className="section-heading"><p className="eyebrow">Devices</p><h4>{nearby.peers.length} joined</h4></div>
                  <div className="nearby-list">
                    {nearby.peers.length === 0 && <p className="empty-state">Waiting for a device to open the connection link.</p>}
                    {nearby.peers.map((peer) => <article className="nearby-row" key={peer.id}><div><strong>{peer.displayName}</strong><span>{peer.platform} · {peer.state}</span></div>{peer.state === 'pending' && <div className="panel-actions"><button type="button" onClick={() => approveNearby(peer.id, true)} disabled={busyKey !== null}>Approve</button><button type="button" onClick={() => approveNearby(peer.id, false)} disabled={busyKey !== null}>Reject</button></div>}</article>)}
                  </div>
                </section>
                <section className="node-section">
                  <div className="section-heading nearby-files-heading"><div><p className="eyebrow">Files</p><h4>{nearby.files.length} in session</h4></div><div className="panel-actions"><button type="button" onClick={selectNearbyFiles} disabled={busyKey !== null}>Choose files</button><button type="button" onClick={() => nativeApp()?.OpenNearbyInbox?.()}>Open inbox</button></div></div>
                  <div className="nearby-list">{nearby.files.length === 0 && <p className="empty-state">No files transferred or offered yet.</p>}{nearby.files.map((file) => <article className="nearby-row" key={file.id}><div><strong>{file.name}</strong><span>{file.ownerPeerId ? 'Received' : 'Offered by this desktop'} · {formatBytes(file.size)}</span></div><span className="node-pill">{file.state}</span></article>)}</div>
                </section>
              </>
            )}
          </section>
        )}

        {activeView === 'events' && (
        <section className="events-panel" aria-label="Received channel events">
          <div className="panel-header">
            <div>
              <p className="eyebrow">Inbound data</p>
              <h3>Received channel events</h3>
            </div>
            <div className="panel-actions">
              <button type="button" onClick={loadEvents} disabled={busyKey !== null}>
                Refresh
              </button>
              <button type="button" onClick={ingestSampleEvent} disabled={busyKey !== null}>
                {busyKey === 'events:sample' ? 'Receiving...' : 'Sample event'}
              </button>
            </div>
          </div>
          {eventNotice && <div className="panel-notice">{eventNotice}</div>}
          <div className="event-list">
            {events.length === 0 && <p className="empty-state">No channel events received yet.</p>}
            {events.map((event) => (
              <article className="event-row" key={event.id}>
                <div className="event-main">
                  <div>
                    <p className="category">{event.provider || event.adapterId}</p>
                    <h4>{eventTitle(event)}</h4>
                  </div>
                  <span className="event-type">{event.eventType}</span>
                </div>
                {event.text && <p className="event-text">{event.text}</p>}
                <dl className="event-meta">
                  <div>
                    <dt>Adapter</dt>
                    <dd>{event.adapterId}</dd>
                  </div>
                  <div>
                    <dt>Channel</dt>
                    <dd>{event.channelName || event.channelId || 'unknown'}</dd>
                  </div>
                  <div>
                    <dt>Sender</dt>
                    <dd>{event.senderName || event.senderId || 'unknown'}</dd>
                  </div>
                  <div>
                    <dt>Received</dt>
                    <dd>{formatDate(event.receivedAt)}</dd>
                  </div>
                  <div>
                    <dt>Content</dt>
                    <dd title={event.contentId}>{shortCID(event.contentId)}</dd>
                  </div>
                  <div>
                    <dt>Payload</dt>
                    <dd title={event.payloadCid}>{shortCID(event.payloadCid)}</dd>
                  </div>
                </dl>
              </article>
            ))}
          </div>
        </section>
        )}

        {activeView === 'logs' && selected && (
          <section className="logs-panel">
            <div className="panel-header">
              <div>
                <p className="eyebrow">Selected service</p>
                <h3>{selected.name}</h3>
              </div>
              <span className={`status ${selected.status}`}>{selected.status}</span>
            </div>
            <pre>{selected.logs.length > 0 ? selected.logs.join('\n') : 'No logs yet.'}</pre>
          </section>
        )}

        {activeView === 'browser' && (
          <section className="nodes-panel browser-panel" aria-label="Browser extensions">
            <div className="panel-header">
              <div>
                <p className="eyebrow">Browser links</p>
                <h3>Ship the desktop Xallet extension to your browsers</h3>
              </div>
              <div className="panel-actions">
                <button type="button" onClick={loadBrowserLinks} disabled={busyKey !== null}>
                  Refresh
                </button>
              </div>
            </div>
            {browserNotice && <div className="panel-notice">{browserNotice}</div>}

            {!browserLinks ? (
              <p className="empty-state">Load browser links to see detected browsers and load instructions.</p>
            ) : (
              <>
                {!browserLinks.anyBuilt && (
                  <div className="panel-notice">
                    This Xallet app does not contain its extension bundles. Reinstall a complete Xallet desktop build.
                  </div>
                )}

                <section className="node-section">
                  <div className="section-heading">
                    <p className="eyebrow">Installed browsers</p>
                    <h4>{browserLinks.browsers.filter((browser) => browser.detected).length} detected</h4>
                  </div>
                  <div className="browser-grid">
                    {browserLinks.browsers.map((browser) => {
                      const extensionTarget = browser.kind === 'chromium'
                        ? 'chromium'
                        : browser.kind === 'firefox'
                          ? 'firefox'
                          : undefined;
                      const browserExtension = browserLinks.extensions.find(
                        (extension) => extension.id === 'browser-extension' && extension.browser === extensionTarget,
                      );
                      return (
                      <article className={`browser-card ${browser.detected ? 'detected' : ''}`} key={browser.id}>
                        <div className="browser-card-head">
                          <strong>{browser.name}</strong>
                          <span className={`node-pill ${browser.detected ? 'trust-trusted' : 'trust-untrusted'}`}>
                            {browser.detected ? 'installed' : 'not detected'}
                          </span>
                        </div>
                        {browser.detected && browser.path && (
                          <p className="browser-path"><code>{browser.path}</code></p>
                        )}
                        <ol className="browser-steps">
                          {browser.loadSteps.map((step, index) => (
                            <li key={index}>{step}</li>
                          ))}
                        </ol>
                        <div className="browser-card-actions">
                          <span className="browser-url">{browser.extensionUrl}</span>
                          {browserExtension && (
                            <button
                              type="button"
                              onClick={() => saveBrowserExtension(browserExtension)}
                              disabled={busyKey !== null}
                            >
                              Save to Desktop
                            </button>
                          )}
                          {browser.outputDir && browser.kind === 'chromium' && (
                            <button
                              type="button"
                              onClick={() => launchBrowserExtension(browser)}
                              disabled={busyKey !== null}
                              title={`Launch ${browser.name} with the unpacked Xallet extension loaded`}
                            >
                              Launch with extension
                            </button>
                          )}
                          {browser.outputDir && (
                            <button
                              type="button"
                              onClick={() => revealBrowserPath(browser.outputDir!)}
                              disabled={busyKey !== null}
                            >
                              Open bundled folder
                            </button>
                          )}
                        </div>
                        {browser.outputDir && <p className="browser-outdir"><code>{browser.outputDir}</code></p>}
                      </article>
                      );
                    })}
                  </div>
                </section>

                {browserLinks.extensions.length > 0 && (
                  <section className="node-section">
                    <div className="section-heading">
                      <p className="eyebrow">Ready extension builds</p>
                      <h4>{browserLinks.extensions.length} available</h4>
                    </div>
                    <div className="node-table">
                      {browserLinks.extensions.map((extension) => (
                        <article className="node-row" key={`${extension.browser}:${extension.path}`}>
                          <div>
                            <strong>{extension.name}</strong>
                            <span>{extension.browser}</span>
                          </div>
                          <code className="ext-path">{extension.path}</code>
                          <button
                            type="button"
                            onClick={() => saveBrowserExtension(extension)}
                            disabled={busyKey !== null}
                          >
                            Save to Desktop
                          </button>
                          <button type="button" onClick={() => revealBrowserPath(extension.path)} disabled={busyKey !== null}>
                            Open
                          </button>
                        </article>
                      ))}
                    </div>
                  </section>
                )}
              </>
            )}
          </section>
        )}
      </section>
    </main>
  );
}

function eventTitle(event: XalletChannelEvent) {
  const sender = event.senderName || event.senderId || 'Unknown sender';
  const channel = event.channelName || event.channelId || event.provider || event.adapterId;
  return `${sender} in ${channel}`;
}

function syncEventPreview(event: XalletControlEvent): string | null {
  const payload = event.payload;
  if (!payload) return null;
  const body = payload.body as Record<string, unknown> | undefined;
  const text = typeof body?.text === 'string' ? body.text : typeof payload.text === 'string' ? payload.text : '';
  const subject = typeof body?.subject === 'string' ? body.subject : typeof payload.subject === 'string' ? payload.subject : '';
  const source = typeof payload.source === 'string' ? payload.source : '';
  const preview = [subject, text].filter(Boolean).join(' — ').trim();
  return preview ? `${source ? `${source}: ` : ''}${preview.slice(0, 180)}` : null;
}

function shortCID(value?: string) {
  return value ? `${value.slice(0, 12)}…${value.slice(-6)}` : 'unresolved';
}

function formatDate(value: string) {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return value;
  }
  return date.toLocaleString();
}

function formatBytes(value: number) {
  if (value < 1024) return `${value} B`;
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KB`;
  if (value < 1024 * 1024 * 1024) return `${(value / 1024 / 1024).toFixed(1)} MB`;
  return `${(value / 1024 / 1024 / 1024).toFixed(1)} GB`;
}

function actionLabel(target: DesktopTarget) {
  switch (target.action) {
    case 'pull':
      return 'Pull';
    case 'start':
      return 'Start';
    case 'install':
      return 'Install';
    case 'check':
      return 'Check';
    case 'deploy':
      return 'Deploy';
    default:
      return target.kind === 'local' ? 'Run' : 'Run';
  }
}

createRoot(document.getElementById('root') as HTMLElement).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
);
