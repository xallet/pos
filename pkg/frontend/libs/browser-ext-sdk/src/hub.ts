import { XalletIdentity, SpokeInfo, XalletMessage } from './types';

export class XalletHubSDK {
  private spokeRegistry = new Map<string, SpokeInfo>();
  private identity: XalletIdentity;

  constructor(identity: XalletIdentity) {
    this.identity = identity;
    this.setupListeners();
  }

  private setupListeners() {
    // 1. Handle External Messages (Spokes)
    browser.runtime.onMessageExternal?.addListener((message, sender, sendResponse) => {
      const spokeId = sender.id;
      if (!spokeId) return;

      if (message.type === 'REGISTER_SPOKE') {
        const spoke: SpokeInfo = {
          id: spokeId,
          name: message.payload.name,
          state: message.payload.initialState || {},
          uiPath: message.payload.uiPath,
        };
        this.spokeRegistry.set(spokeId, spoke);
        console.log(`[Xallet Browser Extension SDK] Registered spoke: ${spoke.name}`);
        this.notifyUpdate('SPOKES_UPDATED');
        sendResponse({ status: 'success', identity: this.identity });
      }

      if (message.type === 'UPDATE_SPOKE_STATE') {
        const spoke = this.spokeRegistry.get(spokeId);
        if (spoke) {
          spoke.state = { ...spoke.state, ...message.payload };
          this.notifyUpdate('SPOKE_STATE_CHANGED', { spokeId, state: spoke.state });
          sendResponse({ status: 'success' });
        }
      }

      return true;
    });

    // 2. Handle Internal Messages (Sidebar UI)
    browser.runtime.onMessage.addListener((message, sender, sendResponse) => {
      if (message.type === 'GET_IDENTITY') {
        sendResponse(this.identity);
      }
      if (message.type === 'GET_ACTIVE_SPOKES') {
        sendResponse(Array.from(this.spokeRegistry.values()));
      }
      return true;
    });
  }

  private async notifyUpdate(type: string, payload?: any) {
    const tabs = await browser.tabs.query({});
    tabs.forEach(tab => {
      if (tab.id) {
        browser.tabs.sendMessage(tab.id, { type, payload }).catch(() => {});
      }
    });
  }

  public getRegistry() {
    return this.spokeRegistry;
  }
}
