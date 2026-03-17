export type XalletIdentity = {
  username: string;
  id: string;
};

export type SpokeInfo = {
  id: string;
  name: string;
  state: any;
  uiPath?: string; // Path to the spoke's own UI entrypoint
};

export type XalletMessage = 
  | { type: 'REGISTER_SPOKE'; payload: { name: string; initialState?: any; uiPath?: string } }
  | { type: 'UPDATE_SPOKE_STATE'; payload: any }
  | { type: 'GET_IDENTITY' }
  | { type: 'GET_ACTIVE_SPOKES' }
  | { type: 'SPOKES_UPDATED' }
  | { type: 'SPOKE_STATE_CHANGED'; payload: { spokeId: string; state: any } };

export const HUB_NAME = 'Xallet Hub';
