import React, { useState } from 'react';
import './style.css';

const App: React.FC = () => {
  const [note, setNote] = useState('');
  const [status, setStatus] = useState('');

  const saveNote = async () => {
    if (!note.trim()) return;
    
    // Get current tab info
    const [tab] = await browser.tabs.query({ active: true, currentWindow: true });
    
    await browser.runtime.sendMessage({
      type: 'ADD_NOTE',
      payload: { text: note, url: tab.url || 'unknown' }
    });
    
    setNote('');
    setStatus('Note added to Xallet Hub!');
    setTimeout(() => setStatus(''), 2000);
  };

  return (
    <div className="popup-container">
      <h3>Xallet: Personal Note</h3>
      <textarea
        placeholder="Type a note for this page..."
        value={note}
        onChange={(e) => setNote(e.target.value)}
      />
      <button onClick={saveNote}>Pin to Hub</button>
      {status ? <p className="status">{status}</p> : null}
    </div>
  );
};

export default App;
