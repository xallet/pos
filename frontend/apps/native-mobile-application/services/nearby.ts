import { Platform } from 'react-native';
import * as FileSystem from 'expo-file-system/legacy';
import type { DocumentPickerAsset } from 'expo-document-picker';
import type {
  XalletNearbyFile,
  XalletNearbyPeer,
  XalletNearbySession,
} from '@xallet/runtime-core';

export type NearbyConnection = {
  baseUrl: string;
  token: string;
  peer: XalletNearbyPeer;
};

export type NearbyStatus = {
  session: XalletNearbySession;
  peer: XalletNearbyPeer;
};

type JoinResult = {
  token: string;
  peer: XalletNearbyPeer;
};

function parseNearbyLink(value: string) {
  const url = new URL(value.trim());
  if (url.protocol !== 'http:' || !isPrivateNearbyHost(url.hostname)) {
    throw new Error('Nearby links must use a private local-network address.');
  }
  const parts = url.pathname.split('/').filter(Boolean);
  if (parts.length !== 2 || parts[0] !== 'nearby' || !url.hash.slice(1)) {
    throw new Error('This is not a valid Xallet Nearby link.');
  }
  return {
    baseUrl: `${url.origin}/nearby/${encodeURIComponent(parts[1])}`,
    secret: url.hash.slice(1),
  };
}

function isPrivateNearbyHost(host: string) {
  if (host === 'localhost' || host === '127.0.0.1') return true;
  const octets = host.split('.').map(Number);
  if (octets.length !== 4 || octets.some((part) => !Number.isInteger(part) || part < 0 || part > 255)) return false;
  return octets[0] === 10 || octets[0] === 127 || (octets[0] === 192 && octets[1] === 168) || (octets[0] === 172 && octets[1] >= 16 && octets[1] <= 31);
}

async function jsonResponse<T>(response: Response): Promise<T> {
  if (!response.ok) {
    throw new Error((await response.text()).trim() || `Nearby request failed (${response.status}).`);
  }
  return response.json() as Promise<T>;
}

export async function joinNearby(link: string): Promise<NearbyConnection> {
  const { baseUrl, secret } = parseNearbyLink(link);
  const response = await fetch(`${baseUrl}/join`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      secret,
      displayName: `Xallet Mobile (${Platform.OS})`,
      platform: Platform.OS,
    }),
  });
  const result = await jsonResponse<JoinResult>(response);
  return { baseUrl, token: result.token, peer: result.peer };
}

export async function getNearbyStatus(connection: NearbyConnection): Promise<NearbyStatus> {
  return jsonResponse(await fetch(`${connection.baseUrl}/status`, { headers: authorization(connection) }));
}

export async function listNearbyFiles(connection: NearbyConnection): Promise<XalletNearbyFile[]> {
  const result = await jsonResponse<{ files: XalletNearbyFile[] }>(
    await fetch(`${connection.baseUrl}/files`, { headers: authorization(connection) }),
  );
  return result.files;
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
