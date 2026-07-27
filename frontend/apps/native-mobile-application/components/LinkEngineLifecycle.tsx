import { useEffect } from 'react';
import { ensureMobileLinkRuntimeStarted } from '@/services/mobile-link-runtime';

export function LinkEngineLifecycle() {
  useEffect(() => {
    void ensureMobileLinkRuntimeStarted();
  }, []);

  return null;
}
