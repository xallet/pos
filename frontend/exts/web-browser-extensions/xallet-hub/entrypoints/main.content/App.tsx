import React, { useState, useEffect } from 'react';
import type { XalletRegistryServiceManifest, XalletRegistryTargetView } from '@xallet/runtime-core';

type RegistryServiceView = XalletRegistryServiceManifest & {
  targets: XalletRegistryTargetView[];
};

type BrowserUseCommand =
  | 'open_url'
  | 'get_active_tab'
  | 'observe_page'
  | 'click'
  | 'type'
  | 'extract_text'
  | 'run_script'
  | 'screenshot';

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
  browserUse: {
    status: string;
    commands: BrowserUseCommand[];
    activeTab?: {
      id?: number;
      title?: string;
      url?: string;
    };
    lastResult?: unknown;
    history: string[];
  };
};

const commandTemplates: Record<BrowserUseCommand, Record<string, unknown>> = {
  open_url: { url: 'https://example.com' },
  get_active_tab: {},
  observe_page: {},
  click: { selector: 'button' },
  type: { selector: 'input', text: 'hello from xallet' },
  extract_text: { selector: 'body' },
  run_script: { script: 'document.title' },
  screenshot: {},
};

const App: React.FC = () => {
  const [isOpen, setIsOpen] = useState(false);
  const [identity, setIdentity] = useState<{ username: string; id: string } | null>(null);
  const [activeSpokes, setActiveSpokes] = useState<any[]>([]);
  const [registryServices, setRegistryServices] = useState<RegistryServiceView[]>([]);
  const [registryNotice, setRegistryNotice] = useState('');
  const [busyTarget, setBusyTarget] = useState<string | null>(null);
  const [runtime, setRuntime] = useState<HubRuntimeState | null>(null);
  const [hostUrl, setHostUrl] = useState('http://127.0.0.1:8090');
  const [entityId, setEntityId] = useState('entity-local');
  const [pairingToken, setPairingToken] = useState('');
  const [nodeBusy, setNodeBusy] = useState(false);
  const [command, setCommand] = useState<BrowserUseCommand>('observe_page');
  const [payload, setPayload] = useState(JSON.stringify(commandTemplates.observe_page, null, 2));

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

  const fetchRuntime = () => {
    browser.runtime.sendMessage({ type: 'GET_HUB_RUNTIME_STATE' }).then((res) => {
      if (res) {
        setRuntime(res);
        if (res.linkNode?.hostUrl) setHostUrl(res.linkNode.hostUrl);
        if (res.linkNode?.entityId) setEntityId(res.linkNode.entityId);
      }
    });
  };

  useEffect(() => {
    browser.runtime.sendMessage({ type: 'GET_IDENTITY' }).then((res) => {
      setIdentity(res);
    });

    fetchSpokes();
    fetchRegistry();
    fetchRuntime();

    // Listen for updates from background
    const messageListener = (message: any) => {
        if (message.type === 'SPOKES_UPDATED' || message.type === 'SPOKE_STATE_CHANGED') {
            fetchSpokes();
        }
        if (message.type === 'HUB_RUNTIME_STATE_UPDATED') {
            setRuntime(message.payload);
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

          <div className="link-node-section">
            <div className="section-heading">
              <h3>Browser Link Node</h3>
              <span className={`node-status ${runtime?.linkNode.status ?? 'initializing'}`}>
                {runtime?.linkNode.status ?? 'initializing'}
              </span>
            </div>
            <p className="id-tag">{runtime?.linkNode.nodeId ?? 'identity loading'}</p>
            <label>
              <span>Host</span>
              <input value={hostUrl} onChange={(event) => setHostUrl(event.target.value)} />
            </label>
            <div className="pairing-grid">
              <label>
                <span>Entity</span>
                <input value={entityId} onChange={(event) => setEntityId(event.target.value)} />
              </label>
              <label>
                <span>Pairing token</span>
                <input value={pairingToken} onChange={(event) => setPairingToken(event.target.value)} />
              </label>
            </div>
            <div className="node-actions">
              <button type="button" onClick={discoverHost} disabled={nodeBusy}>Discover</button>
              <button type="button" onClick={pairHost} disabled={nodeBusy || !pairingToken.trim()}>Pair</button>
              <button type="button" onClick={flushOutbox} disabled={nodeBusy || runtime?.linkNode.status !== 'paired'}>Flush</button>
            </div>
            <dl className="node-facts">
              <div><dt>Outbox</dt><dd>{runtime?.linkNode.outboxDepth ?? 0}</dd></div>
              <div><dt>Cursor</dt><dd>{runtime?.linkNode.syncCursor ?? 'none'}</dd></div>
              <div><dt>Last sync</dt><dd>{runtime?.linkNode.lastSyncAt ? new Date(runtime.linkNode.lastSyncAt).toLocaleTimeString() : 'never'}</dd></div>
            </dl>
            {runtime?.linkNode.lastError && <p className="node-error">{runtime.linkNode.lastError}</p>}
          </div>

          <div className="builtin-browser-use">
            <div className="section-heading">
              <h3>Browser Use</h3>
              <span className="node-status paired">{runtime?.browserUse.status ?? 'ready'}</span>
            </div>
            <p>{runtime?.browserUse.activeTab?.title ?? 'No active tab'}</p>
            <div className="command-grid">
              {(runtime?.browserUse.commands ?? []).map((item) => (
                <button
                  key={item}
                  className={item === command ? 'selected' : ''}
                  type="button"
                  onClick={() => selectCommand(item)}
                >
                  {item}
                </button>
              ))}
            </div>
            <textarea value={payload} onChange={(event) => setPayload(event.target.value)} spellCheck={false} />
            <button className="target-action" type="button" onClick={runBrowserCommand}>Run</button>
            <pre className="browser-result">{JSON.stringify(runtime?.browserUse.lastResult ?? null, null, 2)}</pre>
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

  function selectCommand(nextCommand: BrowserUseCommand) {
    setCommand(nextCommand);
    setPayload(JSON.stringify(commandTemplates[nextCommand] ?? {}, null, 2));
  }

  async function discoverHost() {
    setNodeBusy(true);
    try {
      await browser.runtime.sendMessage({ type: 'XALLET_DISCOVER_HOST', hostUrl });
      fetchRuntime();
    } finally {
      setNodeBusy(false);
    }
  }

  async function pairHost() {
    setNodeBusy(true);
    try {
      await browser.runtime.sendMessage({
        type: 'XALLET_PAIR_HOST',
        hostUrl,
        entityId,
        token: pairingToken,
      });
      setPairingToken('');
      fetchRuntime();
    } finally {
      setNodeBusy(false);
    }
  }

  async function flushOutbox() {
    setNodeBusy(true);
    try {
      await browser.runtime.sendMessage({ type: 'XALLET_FLUSH_OUTBOX' });
      fetchRuntime();
    } finally {
      setNodeBusy(false);
    }
  }

  async function runBrowserCommand() {
    let parsedPayload: Record<string, unknown> = {};
    try {
      parsedPayload = payload.trim() ? JSON.parse(payload) : {};
    } catch (error) {
      setPayload(JSON.stringify({ error: error instanceof Error ? error.message : String(error) }, null, 2));
      return;
    }
    await browser.runtime.sendMessage({
      type: 'BROWSER_USE_COMMAND',
      command,
      payload: parsedPayload,
    });
    fetchRuntime();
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
