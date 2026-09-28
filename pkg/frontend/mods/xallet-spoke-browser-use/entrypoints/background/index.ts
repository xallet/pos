import { XalletSpokeSDK } from '@xallet/browser-ext-sdk';

type BrowserUseCommand =
  | 'open_url'
  | 'get_active_tab'
  | 'observe_page'
  | 'click'
  | 'type'
  | 'extract_text'
  | 'run_script'
  | 'screenshot';

type BrowserUseRequest = {
  type: 'BROWSER_USE_COMMAND';
  command: BrowserUseCommand;
  payload?: Record<string, unknown>;
};

type BrowserUseState = {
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

const commands: BrowserUseCommand[] = [
  'open_url',
  'get_active_tab',
  'observe_page',
  'click',
  'type',
  'extract_text',
  'run_script',
  'screenshot',
];

export default defineBackground(() => {
  let currentState: BrowserUseState = {
    status: 'Ready',
    commands,
    history: ['Browser-use spoke ready.'],
  };

  const sdk = new XalletSpokeSDK('Browser Use', currentState, 'entrypoints/browser-use-ui/index.html');

  browser.runtime.onMessage.addListener((message, _sender, sendResponse) => {
    if (message.type === 'GET_SPOKE_STATE') {
      sendResponse(currentState);
      return true;
    }

    if (message.type === 'BROWSER_USE_COMMAND') {
      handleCommand(message).then(sendResponse).catch((error) => {
        const result = { ok: false, error: error instanceof Error ? error.message : String(error) };
        updateState({ status: 'Command failed', lastResult: result });
        sendResponse(result);
      });
      return true;
    }

    return false;
  });

  browser.runtime.onMessageExternal?.addListener((message, _sender, sendResponse) => {
    if (message.type !== 'BROWSER_USE_COMMAND') {
      return false;
    }

    handleCommand(message).then(sendResponse).catch((error) => {
      sendResponse({ ok: false, error: error instanceof Error ? error.message : String(error) });
    });
    return true;
  });

  browser.tabs.onActivated.addListener(() => refreshActiveTab());
  browser.tabs.onUpdated.addListener((_tabId, changeInfo) => {
    if (changeInfo.status === 'complete') {
      refreshActiveTab();
    }
  });

  refreshActiveTab();

  async function handleCommand(message: BrowserUseRequest) {
    const payload = message.payload ?? {};
    appendHistory(`> ${message.command}`);

    switch (message.command) {
      case 'open_url':
        return finish(message.command, await openUrl(String(payload.url ?? '')));
      case 'get_active_tab':
        return finish(message.command, await getActiveTab());
      case 'observe_page':
        return finish(message.command, await observePage());
      case 'click':
        return finish(message.command, await clickSelector(String(payload.selector ?? '')));
      case 'type':
        return finish(message.command, await typeIntoSelector(String(payload.selector ?? ''), String(payload.text ?? '')));
      case 'extract_text':
        return finish(message.command, await extractText(String(payload.selector ?? 'body')));
      case 'run_script':
        return finish(message.command, await runScript(String(payload.script ?? '')));
      case 'screenshot':
        return finish(message.command, await screenshot());
      default:
        return finish(message.command, { ok: false, error: `Unsupported command: ${message.command}` });
    }
  }

  async function openUrl(url: string) {
    if (!url) {
      return { ok: false, error: 'url is required' };
    }

    const tab = await browser.tabs.create({ url });
    return { ok: true, tab: simplifyTab(tab) };
  }

  async function getActiveTab() {
    const tab = await requireActiveTab();
    return { ok: true, tab: simplifyTab(tab) };
  }

  async function observePage() {
    const tab = await requireActiveTab();
    const [result] = await browser.scripting.executeScript({
      target: { tabId: tab.id as number },
      func: (() => ({
        title: document.title,
        url: location.href,
        text: document.body?.innerText?.slice(0, 5000) ?? '',
        selection: window.getSelection()?.toString() ?? '',
      })) as unknown as () => void,
    });

    return { ok: true, tab: simplifyTab(tab), page: result.result };
  }

  async function clickSelector(selector: string) {
    if (!selector) {
      return { ok: false, error: 'selector is required' };
    }

    const tab = await requireActiveTab();
    const [result] = await browser.scripting.executeScript<[string]>({
      target: { tabId: tab.id as number },
      args: [selector],
      func: ((targetSelector: string) => {
        const element = document.querySelector<HTMLElement>(targetSelector);
        if (!element) return { ok: false, error: `No element found for ${targetSelector}` };
        element.click();
        return { ok: true };
      }) as unknown as (targetSelector: string) => void,
    });

    return { tab: simplifyTab(tab), ...(result.result as object) };
  }

  async function typeIntoSelector(selector: string, text: string) {
    if (!selector) {
      return { ok: false, error: 'selector is required' };
    }

    const tab = await requireActiveTab();
    const [result] = await browser.scripting.executeScript<[string, string]>({
      target: { tabId: tab.id as number },
      args: [selector, text],
      func: ((targetSelector: string, value: string) => {
        const element = document.querySelector<HTMLInputElement | HTMLTextAreaElement>(targetSelector);
        if (!element) return { ok: false, error: `No input found for ${targetSelector}` };
        element.focus();
        element.value = value;
        element.dispatchEvent(new Event('input', { bubbles: true }));
        element.dispatchEvent(new Event('change', { bubbles: true }));
        return { ok: true };
      }) as unknown as (targetSelector: string, value: string) => void,
    });

    return { tab: simplifyTab(tab), ...(result.result as object) };
  }

  async function extractText(selector: string) {
    const tab = await requireActiveTab();
    const [result] = await browser.scripting.executeScript<[string]>({
      target: { tabId: tab.id as number },
      args: [selector],
      func: ((targetSelector: string) => {
        const element = document.querySelector<HTMLElement>(targetSelector);
        return { ok: Boolean(element), text: element?.innerText ?? '' };
      }) as unknown as (targetSelector: string) => void,
    });

    return { tab: simplifyTab(tab), ...(result.result as object) };
  }

  async function runScript(script: string) {
    if (!script) {
      return { ok: false, error: 'script is required' };
    }

    const tab = await requireActiveTab();
    const [result] = await browser.scripting.executeScript({
      target: { tabId: tab.id as number },
      args: [script],
      func: (source: string) => {
        const execute = new Function(`return (${source});`);
        return execute();
      },
    });

    return { ok: true, tab: simplifyTab(tab), result: result.result };
  }

  async function screenshot() {
    const tab = await requireActiveTab();
    if (tab.windowId == null) {
      throw new Error('Active tab does not have a window id');
    }

    const dataUrl = await browser.tabs.captureVisibleTab(tab.windowId, { format: 'png' });
    return { ok: true, tab: simplifyTab(tab), dataUrl };
  }

  async function requireActiveTab() {
    const [tab] = await browser.tabs.query({ active: true, currentWindow: true });
    if (!tab?.id) {
      throw new Error('No active tab available');
    }
    return tab;
  }

  async function refreshActiveTab() {
    try {
      const [tab] = await browser.tabs.query({ active: true, currentWindow: true });
      updateState({ activeTab: tab ? simplifyTab(tab) : undefined });
    } catch {
      updateState({ activeTab: undefined });
    }
  }

  function finish(command: BrowserUseCommand, result: unknown) {
    updateState({ status: `${command} complete`, lastResult: result });
    return result;
  }

  function updateState(next: Partial<BrowserUseState>) {
    currentState = { ...currentState, ...next };
    sdk.updateState(currentState);
    browser.runtime.sendMessage({ type: 'STATE_UPDATED', payload: currentState }).catch(() => {});
  }

  function appendHistory(line: string) {
    updateState({ history: [...currentState.history, line].slice(-100), status: 'Running command...' });
  }

  function simplifyTab(tab: browser.tabs.Tab) {
    return {
      id: tab.id,
      title: tab.title,
      url: tab.url,
    };
  }
});
