export const XalletBrowserLinkCapabilities = [
  'browser.context',
  'browser.tabs',
  'browser.scripting',
  'browser.dom',
  'browser.screenshot',
] as const;

export type XalletBrowserUseCommand =
  | 'open_url'
  | 'get_active_tab'
  | 'observe_page'
  | 'click'
  | 'type'
  | 'extract_text'
  | 'run_script'
  | 'screenshot';

export const XalletBrowserUseCommands: XalletBrowserUseCommand[] = [
  'open_url',
  'get_active_tab',
  'observe_page',
  'click',
  'type',
  'extract_text',
  'run_script',
  'screenshot',
];

export type XalletBrowserCommandPayload = {
  command?: XalletBrowserUseCommand;
  payload?: Record<string, unknown>;
};

export function xalletBrowserCommandCapability(command: string): string {
  if (command === 'open_url' || command === 'get_active_tab') return 'browser.tabs';
  if (command === 'observe_page' || command === 'click' || command === 'type' || command === 'extract_text') return 'browser.dom';
  if (command === 'run_script') return 'browser.scripting';
  if (command === 'screenshot') return 'browser.screenshot';
  return '';
}

export function xalletBrowserCommandsForCapabilities(capabilities: readonly string[]): XalletBrowserUseCommand[] {
  return XalletBrowserUseCommands.filter((command) => capabilities.includes(xalletBrowserCommandCapability(command)));
}
