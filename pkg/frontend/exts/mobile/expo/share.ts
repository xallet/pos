import type { EventSubscription } from 'expo-modules-core';
import type { XalletCapabilityEvent } from '@xallet/runtime';
import LinkNative from './link';

export type XalletShareEvent = XalletCapabilityEvent & {
  capability: 'device.share';
  kind: 'share.received';
};

function isShareEvent(event: XalletCapabilityEvent): event is XalletShareEvent {
  return event.capability === 'device.share' && event.kind === 'share.received';
}

export function isShareSupported(): boolean {
  return LinkNative.isSupported();
}

export async function listSharedItems(limit = 100): Promise<XalletShareEvent[]> {
  return (await LinkNative.getCapabilityInbox(limit)).filter(isShareEvent);
}

export function acknowledgeSharedItems(eventIds: string[]): Promise<number> {
  return LinkNative.acknowledgeCapabilityEvents(eventIds);
}

export function subscribeToSharedItems(
  listener: (event: XalletShareEvent) => void,
): EventSubscription {
  return LinkNative.addListener('onCapabilityEvent', (event) => {
    if (isShareEvent(event)) listener(event);
  });
}
