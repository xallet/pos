import { Platform } from 'react-native';
import { LinkPeerClient } from '@xallet/link';
import {
  acknowledgeNativeCapabilityEvents,
  clearNativeLinkPairing,
  getNativeCapabilityInbox,
  getNativeLinkIdentity,
  getNativeLinkPairing,
  isNativeLinkEngineSupported,
  saveNativeLinkPairing,
  signNativePairingClaim,
  startNativeLinkEngine,
  stopNativeLinkEngine,
  subscribeToNativeLinkEngineEvents,
} from '@/services/link-engine';

/** App composition root: all Expo/native dependencies enter the portable SDK here. */
export const mobileLinkClient = new LinkPeerClient({
  adapter: {
    platform: Platform.OS === 'ios' || Platform.OS === 'android' ? Platform.OS : 'web',
    isSupported: isNativeLinkEngineSupported,
    start: startNativeLinkEngine,
    stop: stopNativeLinkEngine,
    getIdentity: getNativeLinkIdentity,
    signPairingClaim: signNativePairingClaim,
    getPairing: getNativeLinkPairing,
    savePairing: saveNativeLinkPairing,
    clearPairing: clearNativeLinkPairing,
    getCapabilityInbox: getNativeCapabilityInbox,
    acknowledgeCapabilityEvents: acknowledgeNativeCapabilityEvents,
    subscribe: listener => subscribeToNativeLinkEngineEvents(event => listener(event.snapshot)),
  },
  initialHostUrl: process.env.EXPO_PUBLIC_XALLET_HOST_URL?.trim(),
});
