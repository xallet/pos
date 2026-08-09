import { useRouter } from 'expo-router';
import { useEffect } from 'react';
import { AppState } from 'react-native';
import { ensureMobileLinkRuntimeStarted } from '@/services/mobile-link-runtime';
import {
  reportNodeSeen,
  syncWhenAvailable,
} from '@/services/mobile-sync';
import {
  subscribeToBrowserOpenURLs,
  takePendingBrowserURL,
} from '@/services/browser-workspace';

const HEARTBEAT_INTERVAL_MS = 60_000;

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

  useEffect(() => {
    const heartbeat = () => {
      void reportNodeSeen().catch(() => {});
      void syncWhenAvailable().catch(() => {});
    };

    heartbeat();
    const interval = setInterval(heartbeat, HEARTBEAT_INTERVAL_MS);
    const subscription = AppState.addEventListener('change', (state) => {
      if (state === 'active') heartbeat();
    });

    return () => {
      clearInterval(interval);
      subscription.remove();
    };
  }, []);

  return null;
}
