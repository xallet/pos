// Public shapes for xallet-api-v1. The canonical endpoint contract is served
// by xalletd at /v1/openapi.json; these types are the lightweight client view.

export type XalletV1OperationStatus =
  | 'accepted'
  | 'running'
  | 'completed'
  | 'blocked'
  | 'requires_approval'
  | 'failed'
  | 'cancelled';

export type XalletV1Resource<T> = { data: T };
export type XalletV1Collection<T> = { data: T[]; nextCursor?: string };
export type XalletV1Error = { error: { code: string; message: string; details?: unknown } };

export type XalletV1Connection = {
  id: string;
  kind: 'account' | 'computer' | 'device';
  name: string;
  status: string;
  provider?: string;
  computerId?: string;
  capabilities?: string[];
  updatedAt: string;
};

export type XalletV1Permission = {
  id: string;
  kind: 'policy' | 'request';
  name: string;
  status: string;
  subject?: string;
  actions?: string[];
  approval?: string;
  updatedAt: string;
};

export type XalletV1Capability = {
  id: string;
  kind: 'package' | 'plugin' | 'organizer' | 'runtime';
  name: string;
  status: string;
  computerId?: string;
  capabilities?: string[];
  updatedAt: string;
};

export type XalletV1Activity = {
  id: string;
  kind: string;
  subject?: string;
  message?: string;
  occurredAt: string;
};

export type XalletV1Operation = {
  id: string;
  entityId: string;
  kind: string;
  subject: string;
  status: XalletV1OperationStatus;
  message?: string;
  result?: Record<string, unknown>;
  createdAt: string;
  updatedAt: string;
  completedAt?: string;
};

export type XalletV1Action = { action: string; input?: unknown };
