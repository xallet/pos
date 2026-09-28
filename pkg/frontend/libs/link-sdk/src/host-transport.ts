import {
  XALLET_LINK_PROTOCOL_VERSION,
  type XalletHostHealth,
  type XalletNodeDiscovery,
  type XalletNodeRecord,
  type XalletNodeRecordInput,
  type XalletPairingClaimInput,
  type XalletPairingClaimResult,
  type XalletSyncEventBatchInput,
  type XalletSyncEventBatchResult,
  type XalletSyncEventPage,
} from '@xallet/runtime';

const DEFAULT_TIMEOUT_MS = 10_000;

export type XalletHostTransportOptions = {
  timeoutMs?: number;
  fetch?: typeof fetch;
};

export class XalletHostTransportError extends Error {
  constructor(
    message: string,
    readonly status?: number,
    readonly responseBody?: string,
  ) {
    super(message);
    this.name = 'XalletHostTransportError';
  }
}

export class XalletHostTransport {
  readonly protocolVersion = XALLET_LINK_PROTOCOL_VERSION;
  readonly baseUrl: string;

  private readonly timeoutMs: number;
  private readonly fetch: typeof fetch;
  private discovery?: XalletNodeDiscovery;

  constructor(baseUrl: string, options: XalletHostTransportOptions = {}) {
    this.baseUrl = normalizeHostUrl(baseUrl);
    this.timeoutMs = options.timeoutMs ?? DEFAULT_TIMEOUT_MS;
    this.fetch = options.fetch ?? globalThis.fetch;
  }

  async health(): Promise<XalletHostHealth> {
    return this.request('/health');
  }

  async discover(): Promise<XalletNodeDiscovery> {
    const discovery = await this.request<XalletNodeDiscovery>('/.well-known/xallet-node');
    if (discovery.service !== 'xalletd') {
      throw new XalletHostTransportError(
        `Expected a xalletd host, received ${discovery.service || 'an unknown service'}.`,
      );
    }
    this.discovery = discovery;
    return discovery;
  }

  async claimPairing(input: XalletPairingClaimInput): Promise<XalletPairingClaimResult> {
    return this.request(this.endpoint('pairingClaim', '/rpc/xallet.peer.v1/pairing/claim'), {
      method: 'POST',
      body: JSON.stringify(input),
    });
  }

  async reportNodeSeen(nodeId: string, input: XalletNodeRecordInput): Promise<XalletNodeRecord> {
    const endpoint = this.endpoint('nodeSeen').replace('{nodeId}', encodeURIComponent(nodeId));
    return this.request(endpoint, {
      method: 'POST',
      body: JSON.stringify(input),
    });
  }

  async readEvents(after?: string, limit = 100): Promise<XalletSyncEventPage> {
    const query = new URLSearchParams({ limit: String(limit) });
    if (after) query.set('after', after);
    return this.request(`${this.endpoint('syncEvents')}?${query}`);
  }

  async sendEvents(input: XalletSyncEventBatchInput): Promise<XalletSyncEventBatchResult> {
    return this.request(this.endpoint('syncEvents'), {
      method: 'POST',
      body: JSON.stringify(input),
    });
  }

  private endpoint(name: string, fallback?: string) {
    const endpoint = this.discovery?.endpoints[name] ?? fallback;
    if (!endpoint) {
      throw new XalletHostTransportError(`Xallet host does not advertise the ${name} transport.`);
    }
    return endpoint;
  }

  private async request<T>(path: string, init: RequestInit = {}): Promise<T> {
    const url = resolveHostEndpoint(this.baseUrl, path);
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), this.timeoutMs);

    try {
      const response = await this.fetch(url, {
        ...init,
        signal: controller.signal,
        headers: {
          Accept: 'application/json',
          ...(init.body ? { 'Content-Type': 'application/json' } : {}),
          ...init.headers,
        },
      });
      if (!response.ok) {
        const responseBody = (await response.text()).trim();
        throw new XalletHostTransportError(
          responseBody || `Xallet host request failed (${response.status}).`,
          response.status,
          responseBody,
        );
      }
      return response.json() as Promise<T>;
    } catch (error) {
      if (error instanceof XalletHostTransportError) throw error;
      if (controller.signal.aborted) {
        throw new XalletHostTransportError(`Xallet host request timed out after ${this.timeoutMs}ms.`);
      }
      throw new XalletHostTransportError(
        error instanceof Error ? error.message : 'The Xallet host request failed.',
      );
    } finally {
      clearTimeout(timeout);
    }
  }
}

export function normalizeHostUrl(value: string) {
  const url = new URL(value.trim());
  if (url.protocol !== 'http:' && url.protocol !== 'https:') {
    throw new XalletHostTransportError('Xallet hosts must use HTTP or HTTPS.');
  }
  if (url.username || url.password || url.search || url.hash) {
    throw new XalletHostTransportError('Xallet host URLs cannot contain credentials, query, or fragment data.');
  }
  url.pathname = url.pathname.replace(/\/+$/, '');
  return url.toString().replace(/\/$/, '');
}

function resolveHostEndpoint(baseUrl: string, path: string) {
  const base = new URL(baseUrl);
  const endpoint = new URL(path, `${base.origin}/`);
  if (endpoint.origin !== base.origin) {
    throw new XalletHostTransportError('Xallet discovery returned a cross-origin endpoint.');
  }
  return endpoint.toString();
}
