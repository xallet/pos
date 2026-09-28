export type BrowserPassportRecordKind = 'bookmark' | 'history' | 'reading-list' | 'extension';
export type BrowserPassportStatus = { supported: boolean; frameworkAvailable?: boolean; platform: 'ios' | 'android' | 'web'; minimumVersion: string; reason?: string | null };
export type BrowserPassportSnapshot = { version: 1; total: number; counts: Record<BrowserPassportRecordKind, number>; sources: string[]; lastImportedAt?: string | null; storage: string };
export type BrowserPassportRecord = { version: 1; id: string; kind: BrowserPassportRecordKind; importedAt: string; sourceApplicationBundleIdentifier?: string; sourceApplicationLocalizedName?: string; data: Record<string, unknown> };
export type BrowserPassportImportResult = { state: 'awaiting-system-transfer' | 'file-import-selected' };
export interface BrowserPassportAdapter {
  getStatus(): BrowserPassportStatus;
  requestImport(): Promise<BrowserPassportImportResult>;
  getSnapshot(): Promise<BrowserPassportSnapshot>;
  listRecords(kind: BrowserPassportRecordKind | null, limit: number): Promise<BrowserPassportRecord[]>;
}
export const EMPTY_BROWSER_PASSPORT_SNAPSHOT: BrowserPassportSnapshot = { version: 1, total: 0, counts: { bookmark: 0, history: 0, 'reading-list': 0, extension: 0 }, sources: [], storage: 'unavailable' };
export class BrowserPassportClient {
  constructor(private readonly adapter: BrowserPassportAdapter) {}
  getStatus() { return this.adapter.getStatus(); }
  requestImport() { const status = this.getStatus(); if (!status.supported) throw new Error(status.reason ?? 'Browser Passport is unavailable.'); return this.adapter.requestImport(); }
  getSnapshot() { return this.adapter.getSnapshot(); }
  listRecords(kind?: BrowserPassportRecordKind, limit = 40) { return this.adapter.listRecords(kind ?? null, limit); }
}
