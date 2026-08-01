import { Platform } from 'react-native';

import NativeLinkEngine from '@/modules/xallet-link-engine';

export type BrowserPassportRecordKind =
  | 'bookmark'
  | 'history'
  | 'reading-list'
  | 'extension';

export type BrowserPassportStatus = {
  supported: boolean;
  frameworkAvailable?: boolean;
  platform: 'ios' | 'android' | 'web';
  minimumVersion: string;
  reason?: string | null;
};

export type BrowserPassportSnapshot = {
  version: 1;
  total: number;
  counts: Record<BrowserPassportRecordKind, number>;
  sources: string[];
  lastImportedAt?: string | null;
  storage: string;
};

export type BrowserPassportRecord = {
  version: 1;
  id: string;
  kind: BrowserPassportRecordKind;
  importedAt: string;
  sourceApplicationBundleIdentifier?: string;
  sourceApplicationLocalizedName?: string;
  data: Record<string, unknown>;
};

export type BrowserPassportImportResult = {
  state: 'awaiting-system-transfer' | 'file-import-selected';
};

const EMPTY_SNAPSHOT: BrowserPassportSnapshot = {
  version: 1,
  total: 0,
  counts: { bookmark: 0, history: 0, 'reading-list': 0, extension: 0 },
  sources: [],
  storage: 'unavailable',
};

export function getBrowserPassportStatus(): BrowserPassportStatus {
  if (Platform.OS !== 'ios') {
    return {
      supported: false,
      platform: Platform.OS === 'android' ? 'android' : 'web',
      minimumVersion: '18.4',
      reason: 'Browser Passport is currently available on iOS only.',
    };
  }
  if (!NativeLinkEngine?.getBrowserPassportStatus) {
    return {
      supported: false,
      platform: 'ios',
      minimumVersion: '18.4',
      reason: 'Use an iOS development build compiled with BrowserKit support.',
    };
  }
  return NativeLinkEngine.getBrowserPassportStatus();
}

export async function requestBrowserPassportImport(): Promise<BrowserPassportImportResult> {
  const status = getBrowserPassportStatus();
  if (!status.supported || !NativeLinkEngine?.requestBrowserPassportImport) {
    throw new Error(status.reason ?? 'Browser Passport is unavailable.');
  }
  return NativeLinkEngine.requestBrowserPassportImport();
}

export async function getBrowserPassportSnapshot(): Promise<BrowserPassportSnapshot> {
  if (Platform.OS !== 'ios' || !NativeLinkEngine?.getBrowserPassportSnapshot) {
    return EMPTY_SNAPSHOT;
  }
  return NativeLinkEngine.getBrowserPassportSnapshot();
}

export async function listBrowserPassportRecords(
  kind?: BrowserPassportRecordKind,
  limit = 40,
): Promise<BrowserPassportRecord[]> {
  if (Platform.OS !== 'ios' || !NativeLinkEngine?.listBrowserPassportRecords) return [];
  return NativeLinkEngine.listBrowserPassportRecords(kind ?? null, limit);
}
