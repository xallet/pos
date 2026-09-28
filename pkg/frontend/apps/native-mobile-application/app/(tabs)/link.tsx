import { useRouter } from 'expo-router';
import { useState, useSyncExternalStore } from 'react';
import {
  ActivityIndicator,
  Pressable,
  SafeAreaView,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
  Platform,
} from 'react-native';
import { pairMobileLinkHost } from '@/services/mobile-pairing';
import {
  forgetMobileLinkPairing,
  getMobileLinkRuntimeSnapshot,
  subscribeToMobileLinkRuntime,
} from '@/services/mobile-link-runtime';
import {
  getMobileSyncState,
  resetMobileSync,
  runMobileSync,
  subscribeToMobileSync,
} from '@/services/mobile-sync';

export default function LinkScreen() {
  const router = useRouter();
  const runtime = useSyncExternalStore(
    subscribeToMobileLinkRuntime,
    getMobileLinkRuntimeSnapshot,
    getMobileLinkRuntimeSnapshot,
  );
  const [hostUrl, setHostUrl] = useState(
    runtime.pairing?.hostUrl ?? runtime.hostUrl ?? process.env.EXPO_PUBLIC_XALLET_HOST_URL ?? '',
  );
  const [entityId, setEntityId] = useState(runtime.pairing?.entityId ?? '');
  const [token, setToken] = useState('');
  const [busy, setBusy] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [error, setError] = useState('');
  const sync = useSyncExternalStore(subscribeToMobileSync, getMobileSyncState, getMobileSyncState);

  async function pair() {
    setBusy(true);
    setError('');
    try {
      await pairMobileLinkHost({ hostUrl, entityId, token });
      setToken('');
      setSyncing(true);
      await runMobileSync().catch((cause) => {
        setError(cause instanceof Error ? cause.message : 'Initial sync failed.');
      });
      setSyncing(false);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Pairing failed.');
    } finally {
      setBusy(false);
      setSyncing(false);
    }
  }

  async function syncNow() {
    setSyncing(true);
    setError('');
    try {
      await runMobileSync();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Sync failed.');
    } finally {
      setSyncing(false);
    }
  }

  async function forget() {
    setBusy(true);
    setError('');
    try {
      await forgetMobileLinkPairing();
      resetMobileSync();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Unable to clear pairing.');
    } finally {
      setBusy(false);
    }
  }

  return (
    <SafeAreaView style={styles.safe}>
      <ScrollView contentContainerStyle={styles.content}>
        <Text style={styles.eyebrow}>DEVICE LINK</Text>
        <Text style={styles.title}>Connect this phone</Text>
        <Text style={styles.body}>
          Pair this device with a trusted Xallet host. Your signing key stays in the platform
          Keychain or Keystore and never enters React Native.
        </Text>

        <View style={styles.card}>
          <View style={styles.statusRow}>
            <View style={[styles.dot, runtime.pairing ? styles.online : styles.offline]} />
            <Text style={styles.cardTitle}>{runtime.pairing ? 'Paired' : 'Not paired'}</Text>
          </View>
          {runtime.identity ? (
            <>
              <LabelValue label="Node" value={runtime.identity.nodeId} />
              <LabelValue label="Key storage" value={runtime.identity.storage ?? 'native secure storage'} />
            </>
          ) : (
            <Text style={styles.muted}>Native identity is not available in Expo Go.</Text>
          )}
          {runtime.pairing && (
            <>
              <LabelValue label="Host" value={runtime.pairing.hostUrl} />
              <LabelValue label="Entity" value={runtime.pairing.entityId} />
              <LabelValue label="Paired" value={new Date(runtime.pairing.pairedAt).toLocaleString()} />
            </>
          )}
        </View>

        {runtime.pairing && (
          <View style={styles.syncCard}>
            <Text style={styles.passportEyebrow}>SYNC</Text>
            <Text style={styles.cardTitle}>Link sync</Text>
            <Text style={styles.muted}>
              Push device capability events to the host and pull control events owned by this
              entity.
            </Text>
            <View style={styles.syncMeta}>
              {sync.lastSyncAt ? (
                <>
                  <LabelValue label="Last sync" value={new Date(sync.lastSyncAt).toLocaleString()} />
                  <LabelValue label="Pushed" value={String(sync.pushedCount)} />
                  <LabelValue label="Pulled" value={String(sync.pulledCount)} />
                </>
              ) : (
                <Text style={styles.muted}>No sync has run for this pairing yet.</Text>
              )}
            </View>
            {sync.inbound.length > 0 && (
              <View style={styles.inbound}>
                <Text style={styles.inboundTitle}>HOST EVENTS</Text>
                {sync.inbound.slice(-4).map((event) => (
                  <View key={event.id} style={styles.inboundRow}>
                    <Text style={styles.inboundKind}>{event.kind}</Text>
                    <Text style={styles.inboundTime}>
                      {new Date(event.occurredAt).toLocaleString()}
                    </Text>
                  </View>
                ))}
              </View>
            )}
            <Pressable
              accessibilityRole="button"
              disabled={syncing || sync.status === 'syncing'}
              onPress={syncNow}
              style={styles.primaryButton}>
              {syncing || sync.status === 'syncing' ? (
                <ActivityIndicator color="#07120e" />
              ) : (
                <Text style={styles.primaryButtonText}>Sync now</Text>
              )}
            </Pressable>
            {sync.lastError ? <Text style={styles.error}>Sync: {sync.lastError}</Text> : null}
          </View>
        )}

        <View style={styles.passportCard}>
          <Text style={styles.passportEyebrow}>MOBILE CAPABILITY · {Platform.OS.toUpperCase()}</Text>
          <Text style={styles.cardTitle}>Browser Passport</Text>
          <Text style={styles.muted}>
            {Platform.OS === 'ios'
              ? 'Import browser history, bookmarks, Reading List items, and extension metadata through Apple’s private system transfer sheet.'
              : 'Keep Xallet browser history and bookmarks encrypted on Android. Cross-browser imports will use explicit files or Xallet sync.'}
          </Text>
          <Pressable
            accessibilityRole="button"
            onPress={() => router.push('/browser-passport')}
            style={styles.passportButton}>
            <Text style={styles.passportButtonText}>
              Open Browser Passport
            </Text>
          </Pressable>
          <Pressable
            accessibilityRole="button"
            onPress={() => router.push('/browser')}
            style={styles.browserButton}>
            <Text style={styles.browserButtonText}>Open Xallet Browser</Text>
          </Pressable>
        </View>

        {!runtime.pairing ? (
          <View style={styles.card}>
            <Text style={styles.cardTitle}>Pair with xalletd</Text>
            <Text style={styles.muted}>
              Create a one-time link-node token on the host, then enter it here.
            </Text>
            <TextInput
              value={hostUrl}
              onChangeText={setHostUrl}
              style={styles.input}
              autoCapitalize="none"
              autoCorrect={false}
              keyboardType="url"
              placeholder="http://192.168.1.20:8080"
              placeholderTextColor="#728092"
            />
            <TextInput
              value={entityId}
              onChangeText={setEntityId}
              style={styles.input}
              autoCapitalize="none"
              autoCorrect={false}
              placeholder="Entity ID"
              placeholderTextColor="#728092"
            />
            <TextInput
              value={token}
              onChangeText={setToken}
              style={styles.input}
              autoCapitalize="none"
              autoCorrect={false}
              secureTextEntry
              placeholder="One-time pairing token"
              placeholderTextColor="#728092"
            />
            <Pressable
              style={[styles.primaryButton, busy && styles.disabled]}
              disabled={busy || !hostUrl.trim() || !entityId.trim() || !token.trim()}
              onPress={pair}>
              {busy ? (
                <ActivityIndicator color="#07120e" />
              ) : (
                <Text style={styles.primaryButtonText}>Pair this device</Text>
              )}
            </Pressable>
          </View>
        ) : (
          <Pressable style={styles.secondaryButton} disabled={busy} onPress={forget}>
            <Text style={styles.secondaryButtonText}>Forget local pairing</Text>
          </Pressable>
        )}

        {error || runtime.lastError ? (
          <Text style={styles.error}>{error || runtime.lastError}</Text>
        ) : null}
      </ScrollView>
    </SafeAreaView>
  );
}

function LabelValue({ label, value }: { label: string; value: string }) {
  return (
    <View style={styles.detail}>
      <Text style={styles.label}>{label}</Text>
      <Text style={styles.value} selectable>{value}</Text>
    </View>
  );
}

const styles = StyleSheet.create({
  safe: { flex: 1, backgroundColor: '#081018' },
  content: { padding: 20, paddingBottom: 80, gap: 16 },
  eyebrow: { color: '#70e1b2', fontSize: 12, fontWeight: '800', letterSpacing: 1.4 },
  title: { color: '#f5f8fc', fontSize: 34, fontWeight: '800' },
  body: { color: '#aab8c7', fontSize: 15, lineHeight: 22, marginBottom: 4 },
  card: {
    backgroundColor: '#101d2a',
    borderColor: '#294156',
    borderWidth: 1,
    borderRadius: 18,
    padding: 20,
    gap: 14,
  },
  passportCard: {
    backgroundColor: '#11231f',
    borderColor: '#285d50',
    borderWidth: 1,
    borderRadius: 18,
    padding: 20,
    gap: 12,
  },
  passportEyebrow: { color: '#70e1b2', fontSize: 11, fontWeight: '800', letterSpacing: 1.2 },
  syncCard: {
    backgroundColor: '#0f1d14',
    borderColor: '#2a6a58',
    borderWidth: 1,
    borderRadius: 18,
    padding: 20,
    gap: 12,
  },
  syncMeta: { gap: 8, marginBottom: 4 },
  inbound: { borderTopColor: '#2a6a58', borderTopWidth: 1, gap: 8, paddingTop: 12 },
  inboundTitle: { color: '#70e1b2', fontSize: 10, fontWeight: '800', letterSpacing: 1.2 },
  inboundRow: {
    alignItems: 'center',
    flexDirection: 'row',
    justifyContent: 'space-between',
    gap: 10,
  },
  inboundKind: { color: '#eef2ff', fontSize: 13, fontWeight: '700', flexShrink: 1 },
  inboundTime: { color: '#728092', fontSize: 11, flexShrink: 0 },
  passportButton: {
    alignItems: 'center',
    backgroundColor: '#70e1b2',
    borderRadius: 12,
    minHeight: 46,
    justifyContent: 'center',
    paddingHorizontal: 14,
  },
  passportButtonText: { color: '#07120e', fontWeight: '800' },
  browserButton: {
    alignItems: 'center', borderColor: '#397b69', borderRadius: 12, borderWidth: 1,
    minHeight: 44, justifyContent: 'center', paddingHorizontal: 14,
  },
  browserButtonText: { color: '#8ce8c2', fontWeight: '800' },
  statusRow: { flexDirection: 'row', alignItems: 'center', gap: 10 },
  dot: { width: 10, height: 10, borderRadius: 5 },
  online: { backgroundColor: '#70e1b2' },
  offline: { backgroundColor: '#728092' },
  cardTitle: { color: '#f5f8fc', fontSize: 20, fontWeight: '800' },
  muted: { color: '#8fa2b3', fontSize: 14, lineHeight: 20 },
  detail: { gap: 3 },
  label: { color: '#728092', fontSize: 11, fontWeight: '800', textTransform: 'uppercase' },
  value: { color: '#eef2ff', fontSize: 14 },
  input: {
    backgroundColor: '#0b1620',
    borderColor: '#365169',
    borderWidth: 1,
    borderRadius: 12,
    padding: 14,
    color: '#eef2ff',
  },
  primaryButton: {
    backgroundColor: '#70e1b2',
    borderRadius: 12,
    minHeight: 48,
    padding: 14,
    alignItems: 'center',
    justifyContent: 'center',
  },
  primaryButtonText: { color: '#07120e', fontWeight: '800' },
  secondaryButton: {
    backgroundColor: '#263d50',
    borderRadius: 12,
    padding: 14,
    alignItems: 'center',
  },
  secondaryButtonText: { color: '#ff9ba5', fontWeight: '800' },
  disabled: { opacity: 0.55 },
  error: { color: '#ff9ba5', lineHeight: 20 },
});
