import { HUB_NAME, XalletMessage } from './types';

export class XalletSpokeSDK {
  private hubId: string | null = null;
  private name: string;
  private initialState: any;

  constructor(name: string, initialState: any = {}) {
    this.name = name;
    this.initialState = initialState;
    this.discoverHub();
    setInterval(() => this.discoverHub(), 10000);
  }

  private async discoverHub() {
    try {
      const extensions = await browser.management.getAll();
      const hub = extensions.find(ext => ext.name === HUB_NAME && ext.enabled);
      if (hub && hub.id !== this.hubId) {
        this.hubId = hub.id;
        console.log(`[Xallet SDK] Discovered Hub: ${this.hubId}`);
        this.register();
      }
    } catch (e) {
      console.warn('[Xallet SDK] Hub discovery failed (check management permission)');
    }
  }

  private async register() {
    if (!this.hubId) return;
    try {
      const response = await browser.runtime.sendMessage(this.hubId, {
        type: 'REGISTER_SPOKE',
        payload: { name: this.name, initialState: this.initialState }
      });
      console.log(`[Xallet SDK] Registered with Hub:`, response);
      return response;
    } catch (e) {
      console.error('[Xallet SDK] Registration failed:', e);
    }
  }

  public async updateState(state: any) {
    if (!this.hubId) return;
    try {
      return await browser.runtime.sendMessage(this.hubId, {
        type: 'UPDATE_SPOKE_STATE',
        payload: state
      });
    } catch (e) {
      console.error('[Xallet SDK] State update failed:', e);
    }
  }

  public async getIdentity() {
    if (!this.hubId) return null;
    try {
      return await browser.runtime.sendMessage(this.hubId, { type: 'GET_IDENTITY' });
    } catch (e) {
      return null;
    }
  }
}
