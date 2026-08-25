import type { XalletEntityRecoveryDescriptor, XalletProfileSetup, XalletProfileSetupInput } from '@xallet/runtime-core';

const baseURL = 'http://localhost:8090';

type Envelope<T> = { data: T };
type Failure = { error?: { code?: string; message?: string } };

export type DesktopComputer = {
  nodeId: string;
  platform?: string;
  trustLevel: string;
  observedAt?: string;
  health: { status: string; inventoryFresh: boolean; readyRuntimeCount?: number; placementReady: boolean; reasons?: string[] };
  packageCount?: number;
  managerPackageCount?: number;
  builderPackageCount?: number;
  availableBrowserContextCount?: number;
};

export type DesktopComputerSoftware = {
  packages: Array<{ id: string; name: string; roles: Array<'organizer' | 'manager' | 'builder' | 'worker'>; sourceKind?: string; version?: string; capabilities?: string[] }>;
  workers: Array<{ id: string; packageId: string; containerId?: string; status: string; health?: string }>;
  containers: Array<{ id: string; managerPackageId: string; status: string; health?: string }>;
  installations: Array<{ id: string; packageId: string; name: string; version?: string; status: string; provides?: string[] }>;
  relations: Array<{ from: string; to: string; kind: string; confidence?: string }>;
};

export type DesktopComputerDetail = DesktopComputer & { software: DesktopComputerSoftware };

export type DesktopCapability = {
  id: string;
  kind: string;
  name: string;
  status: string;
  title: string;
  summary: string;
  nextAction?: string;
  computerId?: string;
  updatedAt: string;
};

export type DesktopActivity = {
  id: string;
  kind: string;
  title: string;
  summary: string;
  subject?: string;
  action?: string;
  occurredAt: string;
};

export type EntitySecurity = {
  entity: { seedConfigured: boolean; recoveryKitAvailable: boolean; seedFormat?: string; entityFingerprint?: string; legacyRecoveryAvailable?: boolean; updatedAt?: string };
  identity: { id: string; passkeyCount: number; passkeyRequired: boolean };
  passkey: { rpId: string; origins: string[] };
};

export type PasskeyCeremony = { ceremonyId: string; publicKey: unknown };

export async function v1<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(baseURL + path, {
    ...init,
    headers: { 'Content-Type': 'application/json', ...init?.headers },
  });
  const payload = (await response.json().catch(() => ({}))) as Envelope<T> & Failure;
  if (!response.ok) {
    const error = new Error(payload.error?.message || `xalletd returned ${response.status}`);
    Object.assign(error, { code: payload.error?.code });
    throw error;
  }
  return payload.data;
}

export const getEntity = () => v1<XalletProfileSetup>('/v1/entity');
export const createEntity = (input: XalletProfileSetupInput) =>
  v1<XalletProfileSetup>('/v1/entity', { method: 'PUT', body: JSON.stringify(input) });
export const getComputers = () => v1<DesktopComputer[]>('/v1/computers');
export const getComputer = (id: string) => v1<DesktopComputerDetail>(`/v1/computers/${encodeURIComponent(id)}`);
export const getCapabilities = () => v1<DesktopCapability[]>('/v1/capabilities');
export const getActivity = () => v1<DesktopActivity[]>('/v1/activity');
export const getEntitySecurity = () => v1<EntitySecurity>('/v1/entity/security');

export const exportRecoveryKit = () =>
  v1<{ fileName: string; contentType: string; descriptor: XalletEntityRecoveryDescriptor }>('/v1/entity/security/actions', {
    method: 'POST', body: JSON.stringify({ action: 'export-recovery-kit' }),
  });

export const beginPasskeyRegistration = (identityId: string) =>
  v1<PasskeyCeremony>('/v1/entity/security/actions', {
    method: 'POST', body: JSON.stringify({ action: 'begin-passkey-registration', identityId }),
  });

export const finishPasskeyRegistration = (ceremonyId: string, label: string, response: unknown) =>
  v1('/v1/entity/security/actions', {
    method: 'POST', body: JSON.stringify({ action: 'finish-passkey-registration', ceremonyId, label, response }),
  });

export function isNotConfigured(error: unknown): boolean {
  return typeof error === 'object' && error !== null && 'code' in error && (error as { code?: string }).code === 'profile_not_configured';
}

const toArrayBuffer = (value: string) => {
  const padding = '='.repeat((4 - (value.length % 4)) % 4);
  const binary = atob(value.replace(/-/g, '+').replace(/_/g, '/') + padding);
  return Uint8Array.from(binary, (character) => character.charCodeAt(0)).buffer;
};

const fromArrayBuffer = (value: ArrayBuffer) => {
  const bytes = new Uint8Array(value);
  let binary = '';
  bytes.forEach((byte) => { binary += String.fromCharCode(byte); });
  return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
};

export function credentialCreationOptions(value: unknown): PublicKeyCredentialCreationOptions {
  const source = value as { publicKey?: Record<string, unknown>; response?: { publicKey?: Record<string, unknown> } };
  const options = (source.publicKey ?? source.response?.publicKey ?? source) as Record<string, unknown>;
  const user = options.user as Record<string, unknown> | undefined;
  const credentialList = (options.excludeCredentials as Array<Record<string, unknown>> | undefined)?.map((credential) => ({ ...credential, id: toArrayBuffer(String(credential.id)) }));
  return {
    ...(options as unknown as PublicKeyCredentialCreationOptions),
    challenge: toArrayBuffer(String(options.challenge)),
    user: { ...(user as unknown as PublicKeyCredentialUserEntity), id: toArrayBuffer(String(user?.id)) },
    excludeCredentials: credentialList as PublicKeyCredentialDescriptor[] | undefined,
  };
}

export async function createPasskey(options: unknown): Promise<Record<string, unknown>> {
  const credential = await navigator.credentials.create({ publicKey: credentialCreationOptions(options) }) as PublicKeyCredential | null;
  if (!credential) throw new Error('The passkey was not created.');
  const response = credential.response as AuthenticatorAttestationResponse;
  return {
    id: credential.id,
    rawId: fromArrayBuffer(credential.rawId),
    type: credential.type,
    response: {
      clientDataJSON: fromArrayBuffer(response.clientDataJSON),
      attestationObject: fromArrayBuffer(response.attestationObject),
      transports: typeof response.getTransports === 'function' ? response.getTransports() : [],
    },
  };
}

export const passkeysSupported = () => Boolean(window.PublicKeyCredential && navigator.credentials?.create);
