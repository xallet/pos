import { useRouter } from 'expo-router';
import { useEffect } from 'react';
import { ensureMobileLinkRuntimeStarted } from '@/services/mobile-link-runtime';
import {
  subscribeToBrowserOpenURLs,
  takePendingBrowserURL,
} from '@/services/browser-workspace';

export function LinkEngineLifecycle() {
  const router = useRouter();

  useEffect(() => {
    void ensureMobileLinkRuntimeStarted();

    const open = (url: string) => {
      router.push({ pathname: '/browser', params: { url } });
    };
    const pending = takePendingBrowserURL();
    if (pending) open(pending);
    return subscribeToBrowserOpenURLs(({ url }) => {
      takePendingBrowserURL();
      open(url);
    });
  }, [router]);

  return null;
}
