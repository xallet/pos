import { Platform } from 'react-native';
import NativeLinkEngine from '@xallet/mobile-native/link';
import { BrowserPassportClient, EMPTY_BROWSER_PASSPORT_SNAPSHOT } from '@xallet/passport';
import type { BrowserPassportRecordKind, BrowserPassportRecord, BrowserPassportSnapshot, BrowserPassportStatus, BrowserPassportImportResult } from '@xallet/passport';
export type { BrowserPassportRecordKind, BrowserPassportRecord, BrowserPassportSnapshot, BrowserPassportStatus, BrowserPassportImportResult } from '@xallet/passport';

const EMPTY_SNAPSHOT = EMPTY_BROWSER_PASSPORT_SNAPSHOT;

const passport = new BrowserPassportClient({
  getStatus: () => {
    if (Platform.OS !== 'ios' && Platform.OS !== 'android') return { supported: false, platform: 'web', minimumVersion: '18.4', reason: 'Browser Passport requires a native Mobile build.' };
    if (!NativeLinkEngine?.getBrowserPassportStatus) return { supported: false, platform: Platform.OS, minimumVersion: Platform.OS === 'ios' ? '18.4' : '10', reason: 'Use a native Mobile development build with Browser Passport support.' };
    return NativeLinkEngine.getBrowserPassportStatus();
  },
  requestImport: () => NativeLinkEngine!.requestBrowserPassportImport(),
  getSnapshot: () => NativeLinkEngine?.getBrowserPassportSnapshot() ?? Promise.resolve(EMPTY_SNAPSHOT),
  listRecords: (kind, limit) => NativeLinkEngine?.listBrowserPassportRecords(kind, limit) ?? Promise.resolve([]),
});

export function getBrowserPassportStatus(): BrowserPassportStatus {
  return passport.getStatus();
}

export async function requestBrowserPassportImport(): Promise<BrowserPassportImportResult> {
  return passport.requestImport();
}

export async function getBrowserPassportSnapshot(): Promise<BrowserPassportSnapshot> {
  return passport.getSnapshot();
}

export async function listBrowserPassportRecords(
  kind?: BrowserPassportRecordKind,
  limit = 40,
): Promise<BrowserPassportRecord[]> {
  return passport.listRecords(kind, limit);
}
