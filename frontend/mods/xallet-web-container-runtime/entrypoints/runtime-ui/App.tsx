import React, { useEffect, useRef, useState } from 'react';
import type { XalletServiceManifest } from '@xallet/runtime-core';
import './style.css';

type RuntimeState = {
  status: string;
  booted: boolean;
  services: XalletServiceManifest[];
  selectedServiceId: string;
  runningServiceId?: string;
  previewUrl?: string;
  output: string[];
};

const App: React.FC = () => {
  const [state, setState] = useState<RuntimeState>({
    status: 'Initializing Runtime...',
    booted: false,
    services: [],
    selectedServiceId: '',
    output: [],
  });
  const inputRef = useRef<HTMLInputElement>(null);
  const outputRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const messageListener = (message: any) => {
      if (message.type === 'STATE_UPDATED') {
        setState(message.payload);
      }
    };
    browser.runtime.onMessage.addListener(messageListener);

    browser.runtime.sendMessage({ type: 'GET_SPOKE_STATE' }).then(state => {
      if (state) {
        setState(state);
      }
    });

    return () => browser.runtime.onMessage.removeListener(messageListener);
  }, []);

  useEffect(() => {
    if (outputRef.current) {
      outputRef.current.scrollTop = outputRef.current.scrollHeight;
    }
  }, [state.output]);

  const selectedService = state.services.find((service) => service.id === state.selectedServiceId);

  const startService = (serviceId: string) => {
    browser.runtime.sendMessage({ type: 'START_SERVICE', payload: { serviceId } });
  };

  const handleCommand = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter') {
      const command = e.currentTarget.value;
      if (command.trim()) {
        browser.runtime.sendMessage({ type: 'RUN_COMMAND', payload: { command } });
        e.currentTarget.value = '';
      }
    }
  };

  return (
    <div className="runtime-remote-ui">
      <div className="status-header">
        <div>
          <strong>WebContainer Host</strong>
          <span>{selectedService?.name ?? 'No workload selected'}</span>
        </div>
        <span className="status-badge">{state.status}</span>
      </div>

      <div className="service-list">
        {state.services.map((service) => (
          <button
            key={service.id}
            type="button"
            className={service.id === state.selectedServiceId ? 'selected' : ''}
            onClick={() => startService(service.id)}
          >
            <span>{service.name}</span>
            <small>{service.category}</small>
          </button>
        ))}
      </div>

      {state.previewUrl && (
        <a className="preview-link" href={state.previewUrl} target="_blank" rel="noreferrer">
          Open preview
        </a>
      )}

      <div className="terminal-output" ref={outputRef}>
        {state.output.map((line, index) => (
          <div key={index} className="terminal-line">{line}</div>
        ))}
      </div>
      <div className="terminal-input-area">
        <span className="prompt">$</span>
        <input
          ref={inputRef}
          type="text"
          onKeyDown={handleCommand}
          placeholder="npm run start"
          autoFocus
        />
      </div>
    </div>
  );
};

export default App;
