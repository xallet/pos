import type { XalletCapabilityEvent } from '@xallet/runtime-core';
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

export default function IncomingScreen() {
  const [events, setEvents] = useState<XalletCapabilityEvent[]>([]);
  const [loading, setLoading] = useState(true);
  const [lastError, setLastError] = useState<string>();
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

  useFocusEffect(useCallback(() => {
    void refresh();
  }, [refresh]));

  useEffect(() => subscribeToNativeCapabilityEvents(() => {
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
});
