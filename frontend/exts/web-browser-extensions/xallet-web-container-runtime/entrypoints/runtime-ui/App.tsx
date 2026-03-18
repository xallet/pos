import React, { useState, useEffect, useRef } from 'react';
import './style.css';

const App: React.FC = () => {
  const [output, setOutput] = useState<string[]>([]);
  const [status, setStatus] = useState('Initializing Runtime...');
  const inputRef = useRef<HTMLInputElement>(null);
  const outputRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    // Listen for state updates from the background script
    const messageListener = (message: any) => {
      if (message.type === 'STATE_UPDATED') {
        setStatus(message.payload.status);
        setOutput(message.payload.output || []);
      }
    };
    browser.runtime.onMessage.addListener(messageListener);

    // Request initial state
    browser.runtime.sendMessage({ type: 'GET_SPOKE_STATE' }).then(state => {
      if (state) {
        setStatus(state.status);
        setOutput(state.output || []);
      }
    });

    return () => browser.runtime.onMessage.removeListener(messageListener);
  }, []);

  useEffect(() => {
    // Scroll to bottom of output
    if (outputRef.current) {
      outputRef.current.scrollTop = outputRef.current.scrollHeight;
    }
  }, [output]);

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
        <span className="status-badge">{status}</span>
      </div>
      <div className="terminal-output" ref={outputRef}>
        {output.map((line, index) => (
          <div key={index} className="terminal-line">{line}</div>
        ))}
      </div>
      <div className="terminal-input-area">
        <span className="prompt">$</span>
        <input
          ref={inputRef}
          type="text"
          onKeyDown={handleCommand}
          placeholder="Type command here..."
          autoFocus
        />
      </div>
    </div>
  );
};

export default App;
