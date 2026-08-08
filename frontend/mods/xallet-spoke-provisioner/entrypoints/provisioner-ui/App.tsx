import React, { useState, useEffect, useRef } from 'react';
import './style.css';

const App: React.FC = () => {
  const [status, setStatus] = useState('Idle');
  const [logs, setLogs] = useState<string[]>([]);
  const [activeTask, setActiveTask] = useState<string | null>(null);
  const logsRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const messageListener = (message: any) => {
      if (message.type === 'STATE_UPDATED') {
        setStatus(message.payload.status);
        setLogs(message.payload.logs || []);
        setActiveTask(message.payload.activeTask);
      }
    };
    browser.runtime.onMessage.addListener(messageListener);

    browser.runtime.sendMessage({ type: 'GET_SPOKE_STATE' }).then(state => {
      if (state) {
        setStatus(state.status);
        setLogs(state.logs || []);
        setActiveTask(state.activeTask);
      }
    });

    return () => browser.runtime.onMessage.removeListener(messageListener);
  }, []);

  useEffect(() => {
    if (logsRef.current) {
        logsRef.current.scrollTop = logsRef.current.scrollHeight;
    }
  }, [logs]);

  const startTask = (taskName: string) => {
    browser.runtime.sendMessage({ type: 'START_TASK', payload: { task: taskName } });
  };

  return (
    <div className="provisioner-ui">
      <div className="status-bar">
        <span className={`indicator ${status !== 'Idle' && status !== 'Error' ? 'busy' : ''} ${status === 'Error' ? 'error' : ''}`}></span>
        {status}
      </div>

      {!activeTask ? (
        <div className="task-list">
            <h3>Available Automations</h3>
            <button onClick={() => startTask('Cloudflare Onboarding')}>
                ⚡️ Cloudflare Account Setup
            </button>
            <button onClick={() => startTask('Site Audit')}>
                🔍 Basic Site Audit
            </button>
        </div>
      ) : (
        <div className="active-view">
            <div className="logs-container" ref={logsRef}>
                {logs.map((log, idx) => (
                    <div key={idx} className="log-line">{log}</div>
                ))}
            </div>
            <button className="cancel-btn" disabled>Stop Agent (WIP)</button>
        </div>
      )}
    </div>
  );
};

export default App;
