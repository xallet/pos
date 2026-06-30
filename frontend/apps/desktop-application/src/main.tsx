import React from 'react';
import { createRoot } from 'react-dom/client';
import {
  type DesktopDriver,
  type XalletServiceManifest,
  xalletServiceCatalog,
} from '@xallet/runtime-core';
import './styles.css';

const desktopServices = xalletServiceCatalog.filter((service) => service.hosts.desktop?.enabled);

function describeDriver(service: XalletServiceManifest) {
  const driver = service.hosts.desktop?.driver as DesktopDriver | undefined;

  if (!driver) {
    return 'No desktop driver configured yet.';
  }

  if (driver.kind === 'compose') {
    const services = driver.services.join(' ');
    const profiles = driver.profiles?.flatMap((profile) => ['--profile', profile]).join(' ');
    return ['docker compose', profiles, '-f', driver.composeFile, 'up -d', services].filter(Boolean).join(' ');
  }

  return [driver.command, ...(driver.args ?? [])].join(' ');
}

function App() {
  return (
    <main className="shell">
      <aside className="sidebar">
        <div className="brand">
          <span className="brand-mark">X</span>
          <div>
            <h1>Xallet</h1>
            <p>Desktop runtime</p>
          </div>
        </div>
        <nav>
          <a className="active" href="#workloads">Workloads</a>
          <a href="#hosts">Hosts</a>
          <a href="#secrets">Secrets</a>
          <a href="#logs">Logs</a>
        </nav>
      </aside>

      <section className="content">
        <header className="topbar">
          <div>
            <p className="eyebrow">Local orchestrator</p>
            <h2>Run personal infrastructure from one desktop host.</h2>
          </div>
          <button type="button">Start selected</button>
        </header>

        <section id="workloads" className="workload-grid" aria-label="Desktop workloads">
          {desktopServices.map((service) => (
            <article className="workload-card" key={service.id}>
              <div className="workload-header">
                <div>
                  <p className="category">{service.category}</p>
                  <h3>{service.name}</h3>
                </div>
                <span className="status">stopped</span>
              </div>
              <p className="summary">{service.summary}</p>
              <div className="capabilities">
                {service.capabilities.slice(0, 4).map((capability) => (
                  <span key={capability}>{capability}</span>
                ))}
              </div>
              <div className="command">
                <label>Desktop driver</label>
                <code>{describeDriver(service)}</code>
              </div>
              {service.ports && (
                <div className="ports">
                  {service.ports.map((port) => (
                    <a key={`${service.id}-${port.port}`} href={`${port.protocol === 'ws' ? 'ws' : 'http'}://localhost:${port.port}`}>
                      {port.name} :{port.port}
                    </a>
                  ))}
                </div>
              )}
            </article>
          ))}
        </section>
      </section>
    </main>
  );
}

createRoot(document.getElementById('root') as HTMLElement).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
);
