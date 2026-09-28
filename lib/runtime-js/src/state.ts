import type { XalletHostKind, XalletServiceRuntimeState, XalletServiceStatus } from './types';

export function createRuntimeState(
  serviceId: string,
  host: XalletHostKind,
  status: XalletServiceStatus = 'stopped',
): XalletServiceRuntimeState {
  return {
    serviceId,
    host,
    status,
    logs: [],
    updatedAt: new Date().toISOString(),
  };
}

export function appendRuntimeLog(state: XalletServiceRuntimeState, line: string): XalletServiceRuntimeState {
  return {
    ...state,
    logs: [...state.logs, line].slice(-500),
    updatedAt: new Date().toISOString(),
  };
}

export function setRuntimeStatus(
  state: XalletServiceRuntimeState,
  status: XalletServiceStatus,
): XalletServiceRuntimeState {
  return {
    ...state,
    status,
    updatedAt: new Date().toISOString(),
  };
}
