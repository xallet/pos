import { requireOptionalNativeModule } from 'expo-modules-core';

export type NativeNearbySession = {
  id: string;
  advertiserNodeId: string;
  addresses: string[];
  state: 'open' | 'connected' | 'closed' | 'expired';
  capabilities: string[];
  limits: { maxFileBytes: number; maxSessionBytes: number; maxTransfers: number; maxApprovedPeers: number };
  createdAt: string;
  expiresAt: string;
  connectedUntil?: string;
  code: string;
};

export type NativeNearbySnapshot = {
  session?: NativeNearbySession;
  peers: Array<{ id: string; displayName: string; platform: string; publicKey?: string; state: 'pending' | 'approved' | 'rejected'; joinedAt: string; lastActive: string }>;
  files: Array<{ id: string; ownerPeerId?: string; name: string; size: number; mimeType: string; sha256?: string; state: 'ready'; createdAt: string }>;
};

type NativeModule = {
  isSupported(): boolean;
  startSession(advertiserNodeId: string): Promise<NativeNearbySession>;
  stopSession(): Promise<void>;
  getSnapshot(): Promise<NativeNearbySnapshot>;
  approvePeer(peerId: string, approve: boolean): Promise<void>;
  offerFile(uri: string, name: string, size: number, mimeType: string): Promise<void>;
};

export default requireOptionalNativeModule<NativeModule>('XalletNearbyServer');
