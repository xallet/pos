import React, { useEffect, useMemo, useState } from 'react';
import { createRoot } from 'react-dom/client';
import type {
  XalletChannelEvent,
  XalletControlEvent,
  XalletLocalNodeIdentity,
  XalletNodeRecord,
  XalletNearbySnapshot,
  XalletNearbySession,
  XalletNearbyPeer,
  XalletNearbyFile,
  XalletPairingToken,
} from '@xallet/runtime-core';
import './styles.css';
import { RoutingConsole } from './RoutingConsole';

type DesktopPort = {
  name: string;
  port: number;
  protocol: string;
};

type DesktopTarget = {
  id: string;
  name: string;
  kind: string;
  driver: string;
  action: string;
  command: string;
  supported: boolean;
  message: string;
};

type DesktopService = {
  id: string;
  name: string;
  summary: string;
  category: string;
  features?: string[];
  status: 'stopped' | 'running' | 'starting' | 'failed' | 'deployed';
  message: string;
  ports: DesktopPort[];
  targets: DesktopTarget[];
  logs: string[];
  updatedAt: string;
};

type NativeApp = {
  GetServices?: () => Promise<DesktopService[]>;
  GetGatewayStatus?: () => Promise<string>;
  GetNodeIdentity?: () => Promise<XalletLocalNodeIdentity>;
  GetNodes?: () => Promise<XalletNodeRecord[]>;
  CreatePairingToken?: (entityId: string, role: string) => Promise<XalletPairingToken>;
  GetSyncEvents?: () => Promise<XalletControlEvent[]>;
  StartNearbySession?: () => Promise<XalletNearbySession>;
  StopNearbySession?: () => Promise<void>;
  GetNearbySnapshot?: () => Promise<XalletNearbySnapshot>;
  ApproveNearbyPeer?: (peerId: string, approve: boolean) => Promise<XalletNearbyPeer>;
  SelectNearbyFiles?: () => Promise<XalletNearbyFile[]>;
  OpenNearbyInbox?: () => Promise<void>;
  NearbyQRCode?: (address: string) => Promise<string>;
  RunTarget?: (serviceId: string, targetId: string) => Promise<DesktopService>;
  StopLocal?: (serviceId: string) => Promise<DesktopService>;
  RefreshService?: (serviceId: string) => Promise<DesktopService>;
  RefreshLogs?: (serviceId: string) => Promise<DesktopService>;
};

type ActiveView = 'adapters' | 'routing' | 'nearby' | 'nodes' | 'targets' | 'events' | 'logs';

function nativeApp(): NativeApp | undefined {
  return (window as any).go?.main?.App;
}

async function callNative<T>(method: keyof NativeApp, ...args: string[]): Promise<T> {
  const app = nativeApp();
  const fn = app?.[method] as ((...args: string[]) => Promise<T>) | undefined;
  if (!fn) {
    throw new Error('Native desktop bridge is unavailable. Run this app through Wails.');
  }
  return fn(...args);
}

function App() {
  const [services, setServices] = useState<DesktopService[]>([]);
  const [events, setEvents] = useState<XalletChannelEvent[]>([]);
  const [identity, setIdentity] = useState<XalletLocalNodeIdentity | null>(null);
  const [nodes, setNodes] = useState<XalletNodeRecord[]>([]);
  const [syncEvents, setSyncEvents] = useState<XalletControlEvent[]>([]);
  const [selectedId, setSelectedId] = useState('');
  const [activeView, setActiveView] = useState<ActiveView>('adapters');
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

  const selected = useMemo(
    () => services.find((service) => service.id === selectedId) ?? services[0],
    [selectedId, services],
  );

  useEffect(() => {
    loadServices();
    loadGatewayStatus();
    loadEvents();
    loadNodes();
  }, []);

  useEffect(() => {
    if (!nearby?.session?.id || ['closed', 'expired'].includes(nearby.session.state)) return;
    const timer = window.setInterval(loadNearby, 2000);
    return () => window.clearInterval(timer);
  }, [nearby?.session?.id, nearby?.session?.state]);

  async function startNearby() {
    const app = nativeApp();
    if (!app?.StartNearbySession || !app.NearbyQRCode) {
      setNearbyNotice('Run through Wails to start nearby sharing.');
      return;
    }
    setBusyKey('nearby:start'); setNearbyNotice('');
    try {
      const session = await app.StartNearbySession();
      setNearby({ session, peers: [], files: [] });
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

  async function loadServices() {
    const app = nativeApp();
    if (!app?.GetServices) {
      setNotice('Preview mode: Wails bridge is unavailable. Run through Wails to load registry services.');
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

  async function loadGatewayStatus() {
    const app = nativeApp();
    if (!app?.GetGatewayStatus) {
      return;
    }
    try {
      setGatewayStatus(await app.GetGatewayStatus());
    } catch {
      setGatewayStatus('');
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
      setNodeNotice('Preview mode: Wails bridge is unavailable. Run through Wails to manage nodes.');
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
      setNodeNotice('Wails bridge is unavailable.');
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
            <p>Gateway console</p>
          </div>
        </div>
        <nav>
          <button className={activeView === 'adapters' ? 'active' : ''} type="button" onClick={() => setActiveView('adapters')}>
            Adapters
          </button>
          <button className={activeView === 'routing' ? 'active' : ''} type="button" onClick={() => setActiveView('routing')}>
            Router
          </button>
          <button className={activeView === 'nearby' ? 'active' : ''} type="button" onClick={() => { setActiveView('nearby'); loadNearby(); }}>
            Nearby
          </button>
          <button className={activeView === 'nodes' ? 'active' : ''} type="button" onClick={() => setActiveView('nodes')}>
            Nodes
          </button>
          <button className={activeView === 'targets' ? 'active' : ''} type="button" onClick={() => setActiveView('targets')}>
            Targets
          </button>
          <button className={activeView === 'events' ? 'active' : ''} type="button" onClick={() => setActiveView('events')}>
            Events
          </button>
          <button className={activeView === 'logs' ? 'active' : ''} type="button" onClick={() => setActiveView('logs')}>
            Logs
          </button>
        </nav>
      </aside>

      <section className="content">
        <header className="topbar">
          <div>
            <p className="eyebrow">Gateway console</p>
            <h2>Manage account adapters, local runtimes, and cloud routes from one control surface.</h2>
            {gatewayStatus && <p className="gateway-status">{gatewayStatus}</p>}
          </div>
          <div className="topbar-actions">
            <button type="button" onClick={loadServices} disabled={busyKey !== null}>
              Refresh
            </button>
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

        {activeView === 'adapters' && (
          <section className="workload-grid" aria-label="Adapters and runtimes">
            {services.map((service) => (
              <article
                className={`workload-card ${service.id === selected?.id ? 'selected' : ''}`}
                key={service.id}
                onClick={() => setSelectedId(service.id)}
              >
                <div className="workload-header">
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

                {service.targets.some((target) => target.id === 'local' && target.driver === 'compose') && (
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
                    <span>Role</span>
                    <select value={pairingRole} onChange={(event) => setPairingRole(event.target.value)}>
                      <option value="link">link</option>
                      <option value="sync">sync</option>
                      <option value="host">host</option>
					  <option value="host,sync">host + sync</option>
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
                <h4>{nodes.length} nodes</h4>
              </div>
              <div className="node-table">
                {nodes.length === 0 && <p className="empty-state">No paired nodes registered yet.</p>}
                {nodes.map((node) => (
                  <article className="node-row" key={node.nodeId}>
                    <div>
                      <strong>{node.nodeId}</strong>
                      <span>{node.platform} / {node.placement}</span>
                    </div>
					<span className="node-pill">{(node.roles?.length ? node.roles : [node.role]).join(' + ')}</span>
                    <span className={`node-pill trust-${node.trustLevel}`}>{node.trustLevel}</span>
                    <span>{node.syncCursor || 'no cursor'}</span>
                    <span>{formatDate(node.lastSeen)}</span>
                    <div className="node-capabilities">
                      {node.capabilities.slice(0, 4).map((capability) => (
                        <code key={capability}>{capability}</code>
                      ))}
                      {node.capabilities.length > 4 && <code>+{node.capabilities.length - 4}</code>}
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
      </section>
    </main>
  );
}

function eventTitle(event: XalletChannelEvent) {
  const sender = event.senderName || event.senderId || 'Unknown sender';
  const channel = event.channelName || event.channelId || event.provider || event.adapterId;
  return `${sender} in ${channel}`;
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
