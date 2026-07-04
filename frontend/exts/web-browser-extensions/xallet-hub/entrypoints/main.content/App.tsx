import React, { useState, useEffect } from 'react';
import type { XalletRegistryServiceManifest, XalletRegistryTargetView } from '@xallet/runtime-core';

type RegistryServiceView = XalletRegistryServiceManifest & {
  targets: XalletRegistryTargetView[];
};

const App: React.FC = () => {
  const [isOpen, setIsOpen] = useState(false);
  const [identity, setIdentity] = useState<{ username: string; id: string } | null>(null);
  const [activeSpokes, setActiveSpokes] = useState<any[]>([]);
  const [registryServices, setRegistryServices] = useState<RegistryServiceView[]>([]);
  const [registryNotice, setRegistryNotice] = useState('');
  const [busyTarget, setBusyTarget] = useState<string | null>(null);

  const fetchSpokes = () => {
    browser.runtime.sendMessage({ type: 'GET_ACTIVE_SPOKES' }).then((res) => {
        setActiveSpokes(res || []);
    });
  };

  const fetchRegistry = () => {
    browser.runtime.sendMessage({ type: 'GET_REGISTRY_SERVICES' }).then((res) => {
      setRegistryServices(res || []);
    });
  };

  useEffect(() => {
    browser.runtime.sendMessage({ type: 'GET_IDENTITY' }).then((res) => {
      setIdentity(res);
    });

    fetchSpokes();
    fetchRegistry();

    // Listen for updates from background
    const messageListener = (message: any) => {
        if (message.type === 'SPOKES_UPDATED' || message.type === 'SPOKE_STATE_CHANGED') {
            fetchSpokes();
        }
    };
    browser.runtime.onMessage.addListener(messageListener);

    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.altKey && e.code === 'KeyX') {
        setIsOpen((prev) => !prev);
      }
    };

    window.addEventListener('keydown', handleKeyDown);
    return () => {
        window.removeEventListener('keydown', handleKeyDown);
        browser.runtime.onMessage.removeListener(messageListener);
    };
  }, []);

  return (
    <div id="xallet-hub-root" className={isOpen ? 'open' : ''}>
      <button className="toggle-btn" onClick={() => setIsOpen(!isOpen)}>
        {isOpen ? '→' : 'X'}
      </button>

      {isOpen && (
        <div className="sidebar-content">
          <h1>Xallet Hub</h1>
          <p className="subtitle">IDE for Everyday Life</p>
          
          <div className="profile-section">
            {identity ? (
              <>
                <p>User: <strong>{identity.username}</strong></p>
                <p className="id-tag">ID: {identity.id}</p>
              </>
            ) : (
              <p>Initializing...</p>
            )}
          </div>

          <div className="modules-list">
             <h3>Active Modules</h3>
             {activeSpokes.length === 0 ? (
                <div className="module-item empty">
                  No active modules detected.
                </div>
             ) : (
                activeSpokes.map(spoke => (
                   <div key={spoke.id} className="module-item">
                      <div className="module-header">
                        <strong>{spoke.name}</strong>
                      </div>
                      <div className="module-body">
                         {renderSpokeUI(spoke)}
                      </div>
                   </div>
                ))
             )}
          </div>

          <div className="registry-list">
            <h3>Registry</h3>
            {registryNotice && <div className="registry-notice">{registryNotice}</div>}
            {registryServices.length === 0 ? (
              <div className="module-item empty">No registry services bundled.</div>
            ) : (
              registryServices.map((service) => (
                <div key={service.id} className="registry-item">
                  <div className="registry-header">
                    <div>
                      <strong>{service.name}</strong>
                      <span>{service.category || 'service'}</span>
                    </div>
                  </div>
                  <p>{service.summary}</p>
                  <div className="registry-targets">
                    {service.targets.length === 0 ? (
                      <span className="target-note">Desktop or cloud runner only.</span>
                    ) : (
                      service.targets.map((target) => {
                        const key = `${service.id}:${target.id}`;
                        return (
                          <button
                            key={target.id}
                            type="button"
                            className={target.supported ? 'target-action' : 'target-action disabled'}
                            disabled={!target.supported || busyTarget !== null}
                            title={target.message}
                            onClick={() => runRegistryTarget(service.id, target.id)}
                          >
                            {busyTarget === key ? 'Starting...' : target.name}
                          </button>
                        );
                      })
                    )}
                  </div>
                </div>
              ))
            )}
          </div>
        </div>
      )}
    </div>
  );

  async function runRegistryTarget(serviceId: string, targetId: string) {
    const key = `${serviceId}:${targetId}`;
    setBusyTarget(key);
    setRegistryNotice('');
    try {
      const result = await browser.runtime.sendMessage({
        type: 'RUN_REGISTRY_TARGET',
        payload: { serviceId, targetId },
      });
      if (result?.ok === false || result?.error) {
        setRegistryNotice(result.error || 'Target failed.');
      } else {
        setRegistryNotice(result?.message || result?.status || 'Target started.');
        fetchSpokes();
      }
    } catch (error) {
      setRegistryNotice(error instanceof Error ? error.message : 'Target failed.');
    } finally {
      setBusyTarget(null);
    }
  }
};

const renderSpokeUI = (spoke: any) => {
  if (spoke.uiPath) {
    const spokeUrl = `chrome-extension://${spoke.id}/${spoke.uiPath}`;
    return (
      <div className="remote-ui-container">
        <iframe 
          src={spokeUrl} 
          className="spoke-iframe"
          title={`${spoke.name} UI`}
        />
      </div>
    );
  }

  if (spoke.name === 'Notes') {
     const notes = spoke.state?.notes || [];
     return (
        <div className="notes-module">
            {notes.length > 0 ? (
                <ul>
                  {notes.map((n: any, idx: number) => (
                     <li key={idx} className="note-item">
                        <span className="note-text">{n.text}</span>
                        <span className="note-meta">{n.url}</span>
                     </li>
                  ))}
                </ul>
            ) : (
                <p className="muted">No notes for this page.</p>
            )}
        </div>
     );
  }

  if (spoke.name === 'Runtime') {
     const output = spoke.state?.output || [];
     return (
        <div className="runtime-module">
           <p className="small-text">Status: {spoke.state?.status}</p>
           <div className="terminal-view">
              {output.map((line: string, idx: number) => (
                <div key={idx} className="terminal-line">{line}</div>
              ))}
           </div>
           <div className="terminal-input-row">
              <span className="prompt">$</span>
              <input 
                type="text" 
                placeholder="npm start..." 
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    const command = (e.target as HTMLInputElement).value;
                    browser.runtime.sendMessage(spoke.id, { type: 'RUN_COMMAND', payload: { command } });
                    (e.target as HTMLInputElement).value = '';
                  }
                }}
              />
           </div>
        </div>
     );
  }

  return <pre>{JSON.stringify(spoke.state, null, 2)}</pre>;
};

export default App;
