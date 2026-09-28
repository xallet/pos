import type { XalletNearbyFile, XalletNearbyPeer, XalletNearbySession } from '@xallet/runtime';
export type NearbyConnection = { baseUrl: string; token: string; peer: XalletNearbyPeer };
export type NearbyStatus = { session: XalletNearbySession; peer: XalletNearbyPeer };
export type NearbyFetch = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

export function parseNearbyLink(value: string) {
  const url = new URL(value.trim());
  if (url.protocol !== 'http:' || !isPrivateNearbyHost(url.hostname)) throw new Error('Nearby links must use a private local-network address.');
  const parts = url.pathname.split('/').filter(Boolean);
  if (parts.length !== 2 || parts[0] !== 'nearby' || !url.hash.slice(1)) throw new Error('This is not a valid Xallet Nearby link.');
  return { baseUrl: `${url.origin}/nearby/${encodeURIComponent(parts[1])}`, secret: url.hash.slice(1) };
}
export function isPrivateNearbyHost(host: string) {
  if (host === 'localhost' || host === '127.0.0.1') return true;
  const octets = host.split('.').map(Number);
  if (octets.length !== 4 || octets.some(part => !Number.isInteger(part) || part < 0 || part > 255)) return false;
  return octets[0] === 10 || octets[0] === 127 || (octets[0] === 192 && octets[1] === 168) || (octets[0] === 172 && octets[1] >= 16 && octets[1] <= 31);
}
async function jsonResponse<T>(response: Response): Promise<T> {
  if (!response.ok) throw new Error((await response.text()).trim() || `Nearby request failed (${response.status}).`);
  return response.json() as Promise<T>;
}
export class NearbyClient {
  constructor(private readonly fetcher: NearbyFetch = globalThis.fetch, private readonly platform: string = 'unknown') {}
  async join(link: string, displayName = `Xallet (${this.platform})`): Promise<NearbyConnection> {
    const { baseUrl, secret } = parseNearbyLink(link);
    const result = await jsonResponse<{ token: string; peer: XalletNearbyPeer }>(await this.fetcher(`${baseUrl}/join`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ secret, displayName, platform: this.platform }) }));
    return { baseUrl, token: result.token, peer: result.peer };
  }
  async getStatus(connection: NearbyConnection) { return jsonResponse<NearbyStatus>(await this.fetcher(`${connection.baseUrl}/status`, { headers: authorization(connection) })); }
  async listFiles(connection: NearbyConnection) { return (await jsonResponse<{ files: XalletNearbyFile[] }>(await this.fetcher(`${connection.baseUrl}/files`, { headers: authorization(connection) }))).files; }
  async upload(connection: NearbyConnection, input: { name: string; size: number; mimeType?: string; body: BodyInit }, onProgress?: (fraction: number) => void) {
    const response = await this.fetcher(`${connection.baseUrl}/files`, { method: 'POST', headers: { ...authorization(connection), 'Content-Type': input.mimeType || 'application/octet-stream', 'X-Xallet-File-Name': encodeURIComponent(input.name), 'X-Xallet-File-Size': String(input.size) }, body: input.body });
    onProgress?.(response.ok ? 1 : 0);
    return jsonResponse<XalletNearbyFile>(response);
  }
}
function authorization(connection: NearbyConnection) { return { Authorization: `Bearer ${connection.token}` }; }
