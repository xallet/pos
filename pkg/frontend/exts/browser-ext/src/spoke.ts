import { HUB_NAME, XalletControlEventLike, XalletMessage } from './types';

export class XalletSpokeSDK {
  private hubId: string | null = null;
  private name: string;
  private initialState: any;

  private uiPath?: string;

  constructor(name: string, initialState: any = {}, uiPath?: string) {
    this.name = name;
    this.initialState = initialState;
    this.uiPath = uiPath;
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
        this.register({ uiPath: this.uiPath });
      }
    } catch (e) {
      console.warn('[Xallet SDK] Hub discovery failed (check management permission)');
    }
  }

  public async register(options?: { uiPath?: string }) {
    if (!this.hubId) return;
    try {
      const response = await browser.runtime.sendMessage(this.hubId, {
        type: 'REGISTER_SPOKE',
        payload: { 
          name: this.name, 
          initialState: this.initialState,
          uiPath: options?.uiPath 
        }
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

  /**
   * Report a control-plane event from this spoke to the desktop/remote host
   * through the paired hub. The hub stamps entity/node identity and flushes
   * through its sync outbox, so a spoke does not need its own host credentials.
   * Returns { ok: false } when no paired hub is available yet (no-op).
   */
  public async reportEvent(event: XalletControlEventLike) {
    if (!this.hubId) return { ok: false, error: 'hub-unavailable' };
    try {
      return await browser.runtime.sendMessage(this.hubId, {
        type: 'SPOKE_REPORT_EVENT',
        payload: { event },
      });
    } catch (e) {
      return { ok: false, error: e instanceof Error ? e.message : String(e) };
    }
  }
}
