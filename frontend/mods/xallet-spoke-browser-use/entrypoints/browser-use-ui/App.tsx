import React, { useEffect, useState } from 'react';

type BrowserUseState = {
  status: string;
  commands: string[];
  activeTab?: {
    id?: number;
    title?: string;
    url?: string;
  };
  lastResult?: unknown;
  history: string[];
};

const commandTemplates: Record<string, Record<string, unknown>> = {
  open_url: { url: 'https://example.com' },
  get_active_tab: {},
  observe_page: {},
  click: { selector: 'button' },
  type: { selector: 'input', text: 'hello from xallet' },
  extract_text: { selector: 'body' },
  run_script: { script: 'document.title' },
  screenshot: {},
};

export default function App() {
  const [state, setState] = useState<BrowserUseState>({
    status: 'Loading...',
    commands: [],
    history: [],
  });
  const [command, setCommand] = useState('observe_page');
  const [payload, setPayload] = useState(JSON.stringify(commandTemplates.observe_page, null, 2));

  useEffect(() => {
    const listener = (message: any) => {
      if (message.type === 'STATE_UPDATED') {
        setState(message.payload);
      }
    };

    browser.runtime.onMessage.addListener(listener);
    browser.runtime.sendMessage({ type: 'GET_SPOKE_STATE' }).then((nextState) => {
      if (nextState) setState(nextState);
    });

    return () => browser.runtime.onMessage.removeListener(listener);
  }, []);

  const selectCommand = (nextCommand: string) => {
    setCommand(nextCommand);
    setPayload(JSON.stringify(commandTemplates[nextCommand] ?? {}, null, 2));
  };

  const runCommand = async () => {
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
  };

  return (
    <main className="browser-use">
      <header>
        <div>
          <h1>Browser Use</h1>
          <p>{state.activeTab?.title ?? 'No active tab'}</p>
        </div>
        <span>{state.status}</span>
      </header>

      <section className="command-grid">
        {state.commands.map((item) => (
          <button
            key={item}
            className={item === command ? 'selected' : ''}
            type="button"
            onClick={() => selectCommand(item)}
          >
            {item}
          </button>
        ))}
      </section>

      <section className="runner">
        <textarea value={payload} onChange={(event) => setPayload(event.target.value)} spellCheck={false} />
        <button type="button" onClick={runCommand}>
          Run
        </button>
      </section>

      <section className="result">
        <h2>Last result</h2>
        <pre>{JSON.stringify(state.lastResult ?? null, null, 2)}</pre>
      </section>
    </main>
  );
}
