import NativeLinkEngine from '@/modules/xallet-link-engine';
import type { BrowserPassportSnapshot } from '@/services/browser-passport';

export type BrowserOpenURLEvent = { url: string };
export type DefaultBrowserStatus = {
  available: boolean;
  isDefault: boolean;
  platform: 'android';
};

export function takePendingBrowserURL(): string | null {
  return NativeLinkEngine?.takePendingBrowserURL?.() ?? null;
}

export async function saveBrowserBookmark(
  url: string,
  title?: string,
): Promise<BrowserPassportSnapshot> {
  if (!NativeLinkEngine?.saveBrowserBookmark) {
    throw new Error('Saving browser bookmarks requires a native Mobile development build.');
  }
  return NativeLinkEngine.saveBrowserBookmark(url, title ?? null);
}

export function getDefaultBrowserStatus(): DefaultBrowserStatus | null {
  return NativeLinkEngine?.getDefaultBrowserStatus?.() ?? null;
}

export async function requestDefaultBrowserRole() {
  if (!NativeLinkEngine?.requestDefaultBrowserRole) {
    throw new Error('The Android browser role requires a native development build.');
  }
  return NativeLinkEngine.requestDefaultBrowserRole();
}

export function subscribeToBrowserOpenURLs(listener: (event: BrowserOpenURLEvent) => void) {
  const subscription = NativeLinkEngine?.addListener('onBrowserOpenURL', listener);
  return () => subscription?.remove();
}

export function resolveBrowserInput(input: string) {
  const value = input.trim();
  if (!value) return 'https://duckduckgo.com/';

  try {
    const parsed = new URL(value);
    if (parsed.protocol === 'http:' || parsed.protocol === 'https:') return parsed.toString();
  } catch {
    // Continue through hostname and search normalization.
  }

  if (!value.includes(' ') && value.includes('.')) {
    try {
      return new URL(`https://${value}`).toString();
    } catch {
      // Fall back to search.
    }
  }
  return `https://duckduckgo.com/?q=${encodeURIComponent(value)}`;
}
