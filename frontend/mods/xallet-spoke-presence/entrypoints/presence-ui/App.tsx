import React, { useState, useEffect } from 'react';
import './style.css';

const App: React.FC = () => {
  const [status, setStatus] = useState('Initializing Presence...');
  const [assets, setAssets] = useState<any[]>([]);

  useEffect(() => {
    // In a real Spoke UI, we might fetch the current state from our background script
    // or listen for broadcast messages. For now, we'll simulate listening.
    const messageListener = (message: any) => {
        if (message.type === 'STATE_UPDATED') {
            setStatus(message.payload.status);
            setAssets(message.payload.assets || []);
        }
    };
    
    browser.runtime.onMessage.addListener(messageListener);
    
    // Initial fetch
    browser.runtime.sendMessage({ type: 'GET_SPOKE_STATE' }).then(state => {
        if (state) {
            setStatus(state.status);
            setAssets(state.assets || []);
        }
    });

    return () => browser.runtime.onMessage.removeListener(messageListener);
  }, []);

  return (
    <div className="presence-remote-ui">
      <div className="status-badge">{status}</div>
      {assets.length > 0 ? (
        <ul className="asset-list">
          {assets.map((asset) => (
            <li key={asset.id} className="asset-card">
              <span className="asset-icon">📍</span>
              <span className="asset-name">{asset.name}</span>
            </li>
          ))}
        </ul>
      ) : (
        <div className="empty-state">No nearby assets detected.</div>
      )}
    </div>
  );
};

export default App;
