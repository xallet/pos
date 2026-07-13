import React, { useEffect, useMemo, useState } from 'react';
import { createRoot } from 'react-dom/client';
import type { XalletChannelEvent } from '@xallet/runtime-core';
import './styles.css';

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
  RunTarget?: (serviceId: string, targetId: string) => Promise<DesktopService>;
  StopLocal?: (serviceId: string) => Promise<DesktopService>;
  RefreshService?: (serviceId: string) => Promise<DesktopService>;
  RefreshLogs?: (serviceId: string) => Promise<DesktopService>;
};

type ActiveView = 'adapters' | 'targets' | 'events' | 'logs';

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
  const [selectedId, setSelectedId] = useState('');
  const [activeView, setActiveView] = useState<ActiveView>('adapters');
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [notice, setNotice] = useState('');
  const [gatewayStatus, setGatewayStatus] = useState('');
  const [eventNotice, setEventNotice] = useState('');

  const selected = useMemo(
    () => services.find((service) => service.id === selectedId) ?? services[0],
    [selectedId, services],
  );

  useEffect(() => {
    loadServices();
    loadGatewayStatus();
    loadEvents();
  }, []);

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

function formatDate(value: string) {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return value;
  }
  return date.toLocaleString();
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
