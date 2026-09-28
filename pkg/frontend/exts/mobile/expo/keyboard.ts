import type { EventSubscription } from 'expo-modules-core';
import type { XalletCapabilityEvent } from '@xallet/runtime';
import type {
  XalletKeyboardProjection,
  XalletMobileExtensionRegistry,
} from '../contracts';
import LinkNative from './link';

export type XalletKeyboardEvent = XalletCapabilityEvent & {
  capability: 'device.keyboard';
};

export type XalletKeyboardState = {
  registry: XalletMobileExtensionRegistry | null;
  projection: XalletKeyboardProjection | null;
};

function isKeyboardEvent(event: XalletCapabilityEvent): event is XalletKeyboardEvent {
  return event.capability === 'device.keyboard';
}

function parseOptional<T>(value: string | null): T | null {
  return value === null ? null : JSON.parse(value) as T;
}

export function isKeyboardSupported(): boolean {
  return LinkNative.isSupported();
}

export function openKeyboardSettings(): Promise<boolean> {
  return LinkNative.openKeyboardSettings();
}

export async function getKeyboardState(): Promise<XalletKeyboardState> {
  const [registry, projection] = await Promise.all([
    LinkNative.getMobileExtensionRegistry(),
    LinkNative.getKeyboardProjection(),
  ]);
  return {
    registry: parseOptional<XalletMobileExtensionRegistry>(registry),
    projection: parseOptional<XalletKeyboardProjection>(projection),
  };
}

export function setKeyboardState(
  registry: XalletMobileExtensionRegistry,
  projection: XalletKeyboardProjection,
): Promise<void> {
  return LinkNative.setMobileExtensionState(
    JSON.stringify(registry),
    JSON.stringify(projection),
  );
}

export async function listKeyboardEvents(limit = 100): Promise<XalletKeyboardEvent[]> {
  return (await LinkNative.getCapabilityInbox(limit)).filter(isKeyboardEvent);
}

export function acknowledgeKeyboardEvents(eventIds: string[]): Promise<number> {
  return LinkNative.acknowledgeCapabilityEvents(eventIds);
}

export function subscribeToKeyboardEvents(
  listener: (event: XalletKeyboardEvent) => void,
): EventSubscription {
  return LinkNative.addListener('onCapabilityEvent', (event) => {
    if (isKeyboardEvent(event)) listener(event);
  });
}
