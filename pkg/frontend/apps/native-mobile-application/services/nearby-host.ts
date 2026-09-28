import { Platform } from 'react-native';
import type { DocumentPickerAsset } from 'expo-document-picker';
import NearbyServer, { NativeNearbySnapshot } from '@/modules/xallet-nearby-server';
import {
  isNativeLinkEngineSupported,
  startNativeLinkEngine,
} from '@/services/link-engine';

export function canHostNearby() {
  return (Platform.OS === 'android' || Platform.OS === 'ios')
    && isNativeLinkEngineSupported()
    && NearbyServer?.isSupported() === true;
}

export async function startMobileNearbyHost() {
  if (!NearbyServer) throw new Error('Mobile hosting requires an iOS or Android development build.');
  const link = await startNativeLinkEngine();
  return NearbyServer.startSession(link.nodeId);
}

export async function stopMobileNearbyHost() {
  await NearbyServer?.stopSession();
}

export async function getMobileNearbySnapshot(): Promise<NativeNearbySnapshot> {
  if (!NearbyServer) return { peers: [], files: [] };
  return NearbyServer.getSnapshot();
}

export async function approveMobileNearbyPeer(peerId: string, approve: boolean) {
  if (!NearbyServer) throw new Error('Mobile nearby hosting is unavailable.');
  await NearbyServer.approvePeer(peerId, approve);
}

export async function offerMobileNearbyFile(asset: DocumentPickerAsset) {
  if (!NearbyServer) throw new Error('Mobile nearby hosting is unavailable.');
  if (asset.size === undefined) throw new Error('The selected file does not report its size.');
  await NearbyServer.offerFile(asset.uri, asset.name, asset.size, asset.mimeType || 'application/octet-stream');
}
