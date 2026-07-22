import { Platform } from 'react-native';
import * as FileSystem from 'expo-file-system/legacy';
import type { DocumentPickerAsset } from 'expo-document-picker';
import NearbyServer, { NativeNearbySnapshot } from '@/modules/xallet-nearby-server';

export function canHostNearby() {
  return Platform.OS === 'android' && NearbyServer?.isSupported() === true;
}

export async function startMobileNearbyHost() {
  if (!NearbyServer) throw new Error('Mobile hosting requires an Android development build.');
  return NearbyServer.startSession(await mobileNodeId());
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

async function mobileNodeId() {
  if (!FileSystem.documentDirectory) return `android-${Date.now()}`;
  const path = `${FileSystem.documentDirectory}xallet-node-id.txt`;
  const info = await FileSystem.getInfoAsync(path);
  if (info.exists) return (await FileSystem.readAsStringAsync(path)).trim();
  const id = `android-${randomId()}`;
  await FileSystem.writeAsStringAsync(path, id);
  return id;
}

function randomId() {
  return 'xxxxxxxxxxxx'.replace(/x/g, () => Math.floor(Math.random() * 16).toString(16));
}
