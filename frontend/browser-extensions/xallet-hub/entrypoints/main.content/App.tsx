import React, { useState, useEffect } from 'react';

const App: React.FC = () => {
  const [isOpen, setIsOpen] = useState(false);
  const [identity, setIdentity] = useState<{ username: string; id: string } | null>(null);

  useEffect(() => {
    // Fetch identity from background script
    browser.runtime.sendMessage({ type: 'GET_IDENTITY' }).then((res) => {
      setIdentity(res);
    });

    const handleKeyDown = (e: KeyboardEvent) => {
      // Toggle sidebar with Alt+X
      if (e.altKey && e.code === 'KeyX') {
        setIsOpen((prev) => !prev);
      }
    };

    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, []);

  return (
    <div id="xallet-hub-root" className={isOpen ? 'open' : ''}>
      <button className="toggle-btn" onClick={() => setIsOpen(!isOpen)}>
        {isOpen ? '→' : 'X'}
      </button>

      {isOpen && (
        <div className="sidebar-content">
          <h1>Xallet IDE</h1>
          <p className="subtitle">Everyday Life Interface</p>
          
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
             <div className="module-item empty">
               No spokes active. Install extensions to add capabilities.
             </div>
          </div>
        </div>
      )}
    </div>
  );
};

export default App;
