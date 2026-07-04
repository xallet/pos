import React, { useEffect, useMemo, useState } from 'react';
import { createRoot } from 'react-dom/client';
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
  status: 'stopped' | 'running' | 'starting' | 'failed' | 'deployed';
  message: string;
  ports: DesktopPort[];
  targets: DesktopTarget[];
  logs: string[];
  updatedAt: string;
};

type NativeApp = {
  GetServices?: () => Promise<DesktopService[]>;
  RunTarget?: (serviceId: string, targetId: string) => Promise<DesktopService>;
  StopLocal?: (serviceId: string) => Promise<DesktopService>;
  RefreshService?: (serviceId: string) => Promise<DesktopService>;
  RefreshLogs?: (serviceId: string) => Promise<DesktopService>;
};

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
  const [selectedId, setSelectedId] = useState('');
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [notice, setNotice] = useState('');

  const selected = useMemo(
    () => services.find((service) => service.id === selectedId) ?? services[0],
    [selectedId, services],
  );

  useEffect(() => {
    loadServices();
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
          <a className="active" href="#services">Adapters</a>
          <a href="#targets">Runners</a>
          <a href="#logs">Logs</a>
        </nav>
      </aside>

      <section className="content">
        <header className="topbar">
          <div>
            <p className="eyebrow">Gateway console</p>
            <h2>Manage account adapters, local runtimes, and cloud routes from one control surface.</h2>
          </div>
          <div className="topbar-actions">
            <button type="button" onClick={loadServices} disabled={busyKey !== null}>
              Refresh
            </button>
            <button type="button" onClick={refreshLogs} disabled={busyKey !== null || !selected}>
              Logs
            </button>
          </div>
        </header>

        {notice && <div className="notice">{notice}</div>}

        <section id="services" className="workload-grid" aria-label="Adapters and runtimes">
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

              <div className="target-list" id="targets">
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

        {selected && (
          <section id="logs" className="logs-panel">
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
