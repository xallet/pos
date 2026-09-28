import { Platform } from 'react-native';
import * as FileSystem from 'expo-file-system/legacy';
import type { DocumentPickerAsset } from 'expo-document-picker';
import type {
  XalletNearbyFile,
  XalletNearbyPeer,
  XalletNearbySession,
} from '@xallet/runtime';
import { NearbyClient } from '@xallet/nearby';

export type NearbyConnection = {
  baseUrl: string;
  token: string;
  peer: XalletNearbyPeer;
};

export type NearbyStatus = {
  session: XalletNearbySession;
  peer: XalletNearbyPeer;
};

const nearbyClient = new NearbyClient(globalThis.fetch, Platform.OS);

export async function joinNearby(link: string): Promise<NearbyConnection> {
  return nearbyClient.join(link, `Xallet Mobile (${Platform.OS})`);
}

export async function getNearbyStatus(connection: NearbyConnection): Promise<NearbyStatus> {
  return nearbyClient.getStatus(connection);
}

export async function listNearbyFiles(connection: NearbyConnection): Promise<XalletNearbyFile[]> {
  return nearbyClient.listFiles(connection);
}

export async function uploadNearbyFile(
  connection: NearbyConnection,
  asset: DocumentPickerAsset,
  onProgress: (progress: number) => void,
) {
  if (asset.size === undefined) throw new Error('The selected file does not report its size.');
  const task = FileSystem.createUploadTask(
    `${connection.baseUrl}/files`,
    asset.uri,
    {
      httpMethod: 'POST',
      uploadType: FileSystem.FileSystemUploadType.BINARY_CONTENT,
      headers: {
        ...authorization(connection),
        'Content-Type': asset.mimeType || 'application/octet-stream',
        'X-Xallet-File-Name': encodeURIComponent(asset.name),
        'X-Xallet-File-Size': String(asset.size),
      },
    },
    ({ totalBytesSent, totalBytesExpectedToSend }) => onProgress(totalBytesExpectedToSend ? totalBytesSent / totalBytesExpectedToSend : 0),
  );
  const result = await task.uploadAsync();
  if (!result || result.status < 200 || result.status >= 300) {
    throw new Error(result?.body?.trim() || 'Nearby upload failed.');
  }
  return JSON.parse(result.body) as XalletNearbyFile;
}

export async function downloadNearbyFile(
  connection: NearbyConnection,
  file: XalletNearbyFile,
  onProgress: (progress: number) => void,
) {
  if (!FileSystem.documentDirectory) throw new Error('The mobile document directory is unavailable.');
  const inbox = `${FileSystem.documentDirectory}Nearby Inbox/`;
  await FileSystem.makeDirectoryAsync(inbox, { intermediates: true });
  const destination = await availableMobilePath(inbox, safeFileName(file.name));
  const task = FileSystem.createDownloadResumable(
    `${connection.baseUrl}/files/${encodeURIComponent(file.id)}`,
    destination,
    { headers: authorization(connection) },
    ({ totalBytesWritten, totalBytesExpectedToWrite }) => onProgress(totalBytesExpectedToWrite ? totalBytesWritten / totalBytesExpectedToWrite : 0),
  );
  const result = await task.downloadAsync();
  if (!result) throw new Error('Nearby download was cancelled.');
  return result.uri;
}

function authorization(connection: NearbyConnection) {
  return { Authorization: `Bearer ${connection.token}` };
}

function safeFileName(name: string) {
  const cleaned = name.replace(/[\\/\u0000-\u001f\u007f]/g, '_').trim();
  return cleaned || `nearby-${Date.now()}`;
}

async function availableMobilePath(directory: string, name: string) {
  const dot = name.lastIndexOf('.');
  const stem = dot > 0 ? name.slice(0, dot) : name;
  const extension = dot > 0 ? name.slice(dot) : '';
  for (let suffix = 0; ; suffix += 1) {
    const candidate = `${directory}${stem}${suffix ? ` (${suffix})` : ''}${extension}`;
    if (!(await FileSystem.getInfoAsync(candidate)).exists) return candidate;
  }
}
