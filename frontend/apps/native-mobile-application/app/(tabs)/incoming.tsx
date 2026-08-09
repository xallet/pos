import type { XalletCapabilityEvent } from '@xallet/runtime-core';
import { XALLET_KEYBOARD_STARTER_PACK } from '@/extension-contracts/starter-pack';
import type { XalletInstalledMobileExtension } from '@/extension-contracts/types';
import { useFocusEffect } from 'expo-router';
import { useCallback, useEffect, useState } from 'react';
import {
  ActivityIndicator,
  FlatList,
  Pressable,
  SafeAreaView,
  StyleSheet,
  Text,
  View,
} from 'react-native';

import {
  acknowledgeNativeCapabilityEvents,
  getNativeCapabilityInbox,
  isNativeLinkEngineSupported,
  openNativeKeyboardSettings,
  subscribeToNativeCapabilityEvents,
} from '@/services/link-engine';
import { pushPendingCapabilities } from '@/services/mobile-sync';
import {
  getMobileExtensionRegistry,
  installMobileExtension,
  setMobileExtensionEnabled,
  uninstallMobileExtension,
} from '@/services/mobile-extensions';

export default function IncomingScreen() {
  const [events, setEvents] = useState<XalletCapabilityEvent[]>([]);
  const [loading, setLoading] = useState(true);
  const [lastError, setLastError] = useState<string>();
  const [starterPack, setStarterPack] = useState<XalletInstalledMobileExtension>();
  const [extensionBusy, setExtensionBusy] = useState(false);
  const supported = isNativeLinkEngineSupported();

  const refresh = useCallback(async () => {
    if (!supported) {
      setLoading(false);
      return;
    }
    try {
      setEvents(await getNativeCapabilityInbox());
      setLastError(undefined);
    } catch (error) {
      setLastError(error instanceof Error ? error.message : String(error));
    } finally {
      setLoading(false);
    }
  }, [supported]);

  const refreshExtensions = useCallback(async () => {
    if (!supported) return;
    const registry = await getMobileExtensionRegistry();
    setStarterPack(registry.extensions.find(
      (extension) => extension.manifest.id === XALLET_KEYBOARD_STARTER_PACK.id,
    ));
  }, [supported]);

  useFocusEffect(useCallback(() => {
    void refresh();
    void pushPendingCapabilities().catch(() => {});
    void refreshExtensions().catch((error) => {
      setLastError(error instanceof Error ? error.message : String(error));
    });
  }, [refresh, refreshExtensions]));

  useEffect(() => subscribeToNativeCapabilityEvents(() => {
    void pushPendingCapabilities().catch(() => {});
    void refresh();
  }), [refresh]);

  const acknowledge = useCallback(async (eventId: string) => {
    try {
      await acknowledgeNativeCapabilityEvents([eventId]);
      setEvents((current) => current.filter((event) => event.id !== eventId));
    } catch (error) {
      setLastError(error instanceof Error ? error.message : String(error));
    }
  }, []);

  const updateStarterPack = useCallback(async (
    action: 'install' | 'toggle' | 'remove',
  ) => {
    setExtensionBusy(true);
    try {
      if (action === 'install') {
        await installMobileExtension(XALLET_KEYBOARD_STARTER_PACK);
      } else if (action === 'toggle' && starterPack) {
        await setMobileExtensionEnabled(starterPack.manifest.id, !starterPack.enabled);
      } else if (action === 'remove' && starterPack) {
        await uninstallMobileExtension(starterPack.manifest.id);
      }
      await refreshExtensions();
      setLastError(undefined);
    } catch (error) {
      setLastError(error instanceof Error ? error.message : String(error));
    } finally {
      setExtensionBusy(false);
    }
  }, [refreshExtensions, starterPack]);

  return (
    <SafeAreaView style={styles.safeArea}>
      <View style={styles.header}>
        <View>
          <Text style={styles.eyebrow}>LINK INBOX</Text>
          <Text style={styles.title}>Incoming</Text>
        </View>
        <View style={styles.headerActions}>
          <Pressable
            accessibilityRole="button"
            onPress={() => void openNativeKeyboardSettings()}
            style={styles.refresh}>
            <Text style={styles.refreshText}>Keyboard setup</Text>
          </Pressable>
          <Pressable accessibilityRole="button" onPress={() => void refresh()} style={styles.refresh}>
            <Text style={styles.refreshText}>Refresh</Text>
          </Pressable>
        </View>
      </View>

      <View style={styles.extensionCard}>
        <View style={styles.extensionHeading}>
          <View style={styles.extensionCopy}>
            <Text style={styles.eyebrow}>MOBILE EXTENSION</Text>
            <Text style={styles.extensionTitle}>{XALLET_KEYBOARD_STARTER_PACK.name}</Text>
          </View>
          <View style={[styles.extensionStatus, starterPack?.enabled && styles.extensionStatusActive]}>
            <Text style={styles.extensionStatusText}>
              {starterPack ? (starterPack.enabled ? 'Enabled' : 'Disabled') : 'Available'}
            </Text>
          </View>
        </View>
        <Text style={styles.extensionDescription}>
          UPPER, lower, Title Case, a Thanks! template, and a wallet handoff. Selection is read only
          after you tap an action.
        </Text>
        <View style={styles.extensionActions}>
          {!starterPack ? (
            <Pressable
              disabled={extensionBusy || !supported}
              onPress={() => void updateStarterPack('install')}
              style={styles.extensionPrimary}>
              <Text style={styles.extensionPrimaryText}>
                {extensionBusy ? 'Installing…' : 'Install pack'}
              </Text>
            </Pressable>
          ) : (
            <>
              <Pressable
                disabled={extensionBusy}
                onPress={() => void updateStarterPack('toggle')}
                style={styles.extensionPrimary}>
                <Text style={styles.extensionPrimaryText}>
                  {starterPack.enabled ? 'Disable' : 'Enable'}
                </Text>
              </Pressable>
              <Pressable
                disabled={extensionBusy}
                onPress={() => void updateStarterPack('remove')}
                style={styles.extensionSecondary}>
                <Text style={styles.extensionSecondaryText}>Remove</Text>
              </Pressable>
            </>
          )}
        </View>
      </View>

      {!supported ? (
        <EmptyState text="Incoming capabilities require an iOS or Android development build." />
      ) : loading ? (
        <ActivityIndicator style={styles.loader} />
      ) : events.length === 0 ? (
        <EmptyState text="Shared items and future device capability events will appear here." />
      ) : (
        <FlatList
          contentContainerStyle={styles.list}
          data={events}
          keyExtractor={(event) => event.id}
          renderItem={({ item }) => (
            <View style={styles.card}>
              <View style={styles.cardHeading}>
                <View style={styles.badge}>
                  <Text style={styles.badgeText}>{item.capability}</Text>
                </View>
                <Text style={styles.time}>{new Date(item.receivedAt).toLocaleString()}</Text>
              </View>
              <Text style={styles.kind}>{item.kind}</Text>
              <Text numberOfLines={4} style={styles.payload}>{summarize(item)}</Text>
              <View style={styles.cardFooter}>
                <Text style={styles.source}>{item.source}</Text>
                <Pressable
                  accessibilityLabel={`Acknowledge ${item.kind}`}
                  accessibilityRole="button"
                  onPress={() => void acknowledge(item.id)}
                  style={styles.done}>
                  <Text style={styles.doneText}>Done</Text>
                </Pressable>
              </View>
            </View>
          )}
        />
      )}
      {lastError ? <Text style={styles.error}>{lastError}</Text> : null}
    </SafeAreaView>
  );
}

function summarize(event: XalletCapabilityEvent) {
  const text = typeof event.payload.text === 'string' ? event.payload.text.trim() : '';
  const subject = typeof event.payload.subject === 'string' ? event.payload.subject.trim() : '';
  const attachments = Array.isArray(event.payload.attachments)
    ? `${event.payload.attachments.length} attachment${event.payload.attachments.length === 1 ? '' : 's'}`
    : '';
  return [subject, text, attachments].filter(Boolean).join('\n') || JSON.stringify(event.payload);
}

function EmptyState({ text }: { text: string }) {
  return (
    <View style={styles.empty}>
      <Text style={styles.emptyTitle}>Inbox clear</Text>
      <Text style={styles.emptyText}>{text}</Text>
    </View>
  );
}

const styles = StyleSheet.create({
  safeArea: { backgroundColor: '#07111f', flex: 1 },
  header: {
    alignItems: 'center',
    flexDirection: 'row',
    justifyContent: 'space-between',
    paddingHorizontal: 20,
    paddingVertical: 18,
  },
  eyebrow: { color: '#6f8ba8', fontSize: 11, fontWeight: '800', letterSpacing: 1.6 },
  title: { color: '#f4f8fc', fontSize: 30, fontWeight: '800', marginTop: 3 },
  refresh: { backgroundColor: '#12263a', borderRadius: 10, paddingHorizontal: 14, paddingVertical: 9 },
  refreshText: { color: '#77d7c4', fontSize: 13, fontWeight: '700' },
  headerActions: { alignItems: 'flex-end', gap: 6 },
  loader: { marginTop: 64 },
  list: { gap: 12, paddingBottom: 30, paddingHorizontal: 16 },
  card: {
    backgroundColor: '#0d1b2a',
    borderColor: '#18344d',
    borderRadius: 14,
    borderWidth: 1,
    padding: 15,
  },
  cardHeading: { alignItems: 'center', flexDirection: 'row', justifyContent: 'space-between' },
  badge: { backgroundColor: '#123a3b', borderRadius: 6, paddingHorizontal: 8, paddingVertical: 4 },
  badgeText: { color: '#77d7c4', fontSize: 11, fontWeight: '800' },
  time: { color: '#688199', fontSize: 11 },
  kind: { color: '#f1f6fa', fontSize: 17, fontWeight: '700', marginTop: 13 },
  payload: { color: '#a9bbc9', fontSize: 14, lineHeight: 20, marginTop: 7 },
  cardFooter: {
    alignItems: 'center',
    borderTopColor: '#183044',
    borderTopWidth: 1,
    flexDirection: 'row',
    justifyContent: 'space-between',
    marginTop: 14,
    paddingTop: 12,
  },
  source: { color: '#688199', fontSize: 12 },
  done: { backgroundColor: '#1d4f49', borderRadius: 8, paddingHorizontal: 14, paddingVertical: 7 },
  doneText: { color: '#b8f5e8', fontSize: 12, fontWeight: '800' },
  empty: { alignItems: 'center', marginHorizontal: 30, marginTop: 80 },
  emptyTitle: { color: '#f4f8fc', fontSize: 20, fontWeight: '700' },
  emptyText: { color: '#7890a5', lineHeight: 21, marginTop: 8, textAlign: 'center' },
  error: { backgroundColor: '#3d1720', color: '#ffb4c0', margin: 16, padding: 12 },
  extensionCard: {
    backgroundColor: '#0d1b2a',
    borderColor: '#24425b',
    borderRadius: 14,
    borderWidth: 1,
    marginBottom: 14,
    marginHorizontal: 16,
    padding: 15,
  },
  extensionHeading: {
    alignItems: 'center',
    flexDirection: 'row',
    justifyContent: 'space-between',
  },
  extensionCopy: { flex: 1 },
  extensionTitle: { color: '#f4f8fc', fontSize: 18, fontWeight: '800', marginTop: 4 },
  extensionStatus: {
    backgroundColor: '#263342',
    borderRadius: 999,
    paddingHorizontal: 10,
    paddingVertical: 5,
  },
  extensionStatusActive: { backgroundColor: '#174b43' },
  extensionStatusText: { color: '#b7ccda', fontSize: 11, fontWeight: '800' },
  extensionDescription: { color: '#92a9ba', lineHeight: 19, marginTop: 10 },
  extensionActions: { flexDirection: 'row', gap: 8, marginTop: 13 },
  extensionPrimary: {
    backgroundColor: '#1d665b',
    borderRadius: 8,
    paddingHorizontal: 14,
    paddingVertical: 9,
  },
  extensionPrimaryText: { color: '#d0fff5', fontSize: 12, fontWeight: '800' },
  extensionSecondary: {
    borderColor: '#365069',
    borderRadius: 8,
    borderWidth: 1,
    paddingHorizontal: 14,
    paddingVertical: 9,
  },
  extensionSecondaryText: { color: '#a9bbc9', fontSize: 12, fontWeight: '700' },
});
