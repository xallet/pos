import { useFocusEffect, useRouter } from 'expo-router';
import { useCallback, useState } from 'react';
import {
  ActivityIndicator,
  FlatList,
  Pressable,
  SafeAreaView,
  StyleSheet,
  Text,
  View,
  Platform,
} from 'react-native';

import {
  getBrowserPassportSnapshot,
  getBrowserPassportStatus,
  listBrowserPassportRecords,
  requestBrowserPassportImport,
  type BrowserPassportRecord,
  type BrowserPassportSnapshot,
} from '@/services/browser-passport';

export default function BrowserPassportScreen() {
  const router = useRouter();
  const status = getBrowserPassportStatus();
  const [snapshot, setSnapshot] = useState<BrowserPassportSnapshot>();
  const [records, setRecords] = useState<BrowserPassportRecord[]>([]);
  const [loading, setLoading] = useState(true);
  const [importing, setImporting] = useState(false);
  const [message, setMessage] = useState<string>();
  const [error, setError] = useState<string>();

  const refresh = useCallback(async () => {
    try {
      const [nextSnapshot, nextRecords] = await Promise.all([
        getBrowserPassportSnapshot(),
        listBrowserPassportRecords(undefined, 40),
      ]);
      setSnapshot(nextSnapshot);
      setRecords(nextRecords);
      setError(undefined);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setLoading(false);
    }
  }, []);

  useFocusEffect(useCallback(() => {
    void refresh();
  }, [refresh]));

  const startImport = useCallback(async () => {
    setImporting(true);
    setMessage(undefined);
    setError(undefined);
    try {
      const result = await requestBrowserPassportImport();
      setMessage(result.state === 'awaiting-system-transfer'
        ? 'Transfer approved. iOS will return to Xallet when the source browser finishes.'
        : 'File import is not enabled in this first Browser Passport slice.');
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setImporting(false);
    }
  }, []);

  return (
    <SafeAreaView style={styles.safe}>
      <FlatList
        data={records}
        keyExtractor={(record) => record.id}
        contentContainerStyle={styles.content}
        ListHeaderComponent={(
          <>
            <Text style={styles.eyebrow}>MOBILE · {Platform.OS.toUpperCase()}</Text>
            <Text style={styles.title}>Your browser context, portable.</Text>
            <Text style={styles.body}>
              {Platform.OS === 'ios'
                ? 'Apple’s transfer sheet lets you choose browser data to bring into Xallet. '
                : 'Xallet records its own Android browser history and bookmarks. Cross-browser import will use explicit files or Xallet sync. '}
              Records stay encrypted on this device and are not sent to a paired host automatically.
            </Text>
            <Pressable
              accessibilityRole="button"
              onPress={() => router.push('/browser')}
              style={styles.workspaceButton}>
              <Text style={styles.workspaceButtonText}>Open Xallet Browser</Text>
            </Pressable>

            <View style={[styles.statusCard, !status.supported && styles.statusCardUnavailable]}>
              <View style={styles.statusHeading}>
                <View style={[styles.dot, status.supported ? styles.ready : styles.unavailable]} />
                <Text style={styles.cardTitle}>
                  {status.supported ? 'Ready to import' : 'Cross-browser import unavailable'}
                </Text>
              </View>
              {!status.supported ? <Text style={styles.muted}>{status.reason}</Text> : null}
              <Pressable
                accessibilityRole="button"
                disabled={!status.supported || importing}
                onPress={() => void startImport()}
                style={[styles.primaryButton, (!status.supported || importing) && styles.disabled]}>
                {importing ? (
                  <ActivityIndicator color="#06130e" />
                ) : (
                  <Text style={styles.primaryButtonText}>Import from another browser</Text>
                )}
              </Pressable>
            </View>

            <View style={styles.summaryCard}>
              <View style={styles.summaryHeading}>
                <Text style={styles.cardTitle}>On-device passport</Text>
                <Text style={styles.total}>{snapshot?.total ?? 0}</Text>
              </View>
              <View style={styles.countGrid}>
                <Count label="Bookmarks" value={snapshot?.counts.bookmark ?? 0} />
                <Count label="History" value={snapshot?.counts.history ?? 0} />
                <Count label="Reading List" value={snapshot?.counts['reading-list'] ?? 0} />
                <Count label="Extensions" value={snapshot?.counts.extension ?? 0} />
              </View>
              {snapshot?.sources.length ? (
                <Text style={styles.muted}>Sources: {snapshot.sources.join(', ')}</Text>
              ) : null}
              {snapshot?.lastImportedAt ? (
                <Text style={styles.muted}>
                  Last import: {new Date(snapshot.lastImportedAt).toLocaleString()}
                </Text>
              ) : null}
            </View>

            {message ? <Text style={styles.message}>{message}</Text> : null}
            {error ? <Text style={styles.error}>{error}</Text> : null}
            <Text style={styles.sectionTitle}>Recent records</Text>
            {loading ? <ActivityIndicator style={styles.loader} /> : null}
            {!loading && records.length === 0 ? (
              <Text style={styles.empty}>No browser records have been saved yet.</Text>
            ) : null}
          </>
        )}
        renderItem={({ item }: { item: BrowserPassportRecord }) => (
          <PassportRecordCard record={item} />
        )}
      />
    </SafeAreaView>
  );
}

function Count({ label, value }: { label: string; value: number }) {
  return (
    <View style={styles.count}>
      <Text style={styles.countValue}>{value}</Text>
      <Text style={styles.countLabel}>{label}</Text>
    </View>
  );
}

function PassportRecordCard({ record }: { record: BrowserPassportRecord }) {
  const title = stringValue(record.data.title)
    || stringValue(record.data.displayName)
    || stringValue(record.data.url)
    || record.kind;
  const detail = stringValue(record.data.url)
    || stringValue(record.data.developerName)
    || (record.data.isFolder === true ? 'Bookmark folder' : '');
  return (
    <View style={styles.recordCard}>
      <View style={styles.recordHeading}>
        <Text style={styles.recordKind}>{record.kind.replace('-', ' ')}</Text>
        <Text style={styles.recordSource}>{record.sourceApplicationLocalizedName ?? 'Browser'}</Text>
      </View>
      <Text numberOfLines={2} style={styles.recordTitle}>{title}</Text>
      {detail && detail !== title ? <Text numberOfLines={2} style={styles.recordDetail}>{detail}</Text> : null}
    </View>
  );
}

function stringValue(value: unknown) {
  return typeof value === 'string' ? value : '';
}

const styles = StyleSheet.create({
  safe: { backgroundColor: '#07111a', flex: 1 },
  content: { gap: 14, padding: 20, paddingBottom: 60 },
  eyebrow: { color: '#70e1b2', fontSize: 11, fontWeight: '800', letterSpacing: 1.5 },
  title: { color: '#f5f8fc', fontSize: 34, fontWeight: '800', lineHeight: 39 },
  body: { color: '#a9bac8', fontSize: 15, lineHeight: 22, marginBottom: 4 },
  workspaceButton: {
    alignItems: 'center', borderColor: '#326b5c', borderRadius: 12, borderWidth: 1,
    minHeight: 46, justifyContent: 'center', paddingHorizontal: 16,
  },
  workspaceButtonText: { color: '#8ce8c2', fontWeight: '800' },
  statusCard: {
    backgroundColor: '#10241f', borderColor: '#296453', borderRadius: 18, borderWidth: 1,
    gap: 14, padding: 18,
  },
  statusCardUnavailable: { backgroundColor: '#1d1b20', borderColor: '#514751' },
  statusHeading: { alignItems: 'center', flexDirection: 'row', gap: 10 },
  dot: { borderRadius: 5, height: 10, width: 10 },
  ready: { backgroundColor: '#70e1b2' },
  unavailable: { backgroundColor: '#9a8997' },
  cardTitle: { color: '#f4f7fb', fontSize: 19, fontWeight: '800' },
  muted: { color: '#8fa2b3', fontSize: 13, lineHeight: 19 },
  primaryButton: {
    alignItems: 'center', backgroundColor: '#70e1b2', borderRadius: 12, justifyContent: 'center',
    minHeight: 48, paddingHorizontal: 16,
  },
  primaryButtonText: { color: '#06130e', fontWeight: '800' },
  disabled: { opacity: 0.45 },
  summaryCard: {
    backgroundColor: '#0f1c29', borderColor: '#263f53', borderRadius: 18, borderWidth: 1,
    gap: 14, padding: 18,
  },
  summaryHeading: { alignItems: 'center', flexDirection: 'row', justifyContent: 'space-between' },
  total: { color: '#70e1b2', fontSize: 28, fontWeight: '800' },
  countGrid: { flexDirection: 'row', flexWrap: 'wrap', gap: 10 },
  count: { backgroundColor: '#0a151f', borderRadius: 12, minWidth: '46%', padding: 12 },
  countValue: { color: '#f5f8fc', fontSize: 22, fontWeight: '800' },
  countLabel: { color: '#7f94a7', fontSize: 11, fontWeight: '700', marginTop: 2 },
  message: { color: '#8ce8c2', lineHeight: 20 },
  error: { color: '#ff9ba5', lineHeight: 20 },
  sectionTitle: { color: '#f5f8fc', fontSize: 21, fontWeight: '800', marginTop: 8 },
  loader: { marginVertical: 24 },
  empty: { color: '#7f94a7', lineHeight: 20, paddingVertical: 12 },
  recordCard: {
    backgroundColor: '#0d1925', borderColor: '#20374a', borderRadius: 14, borderWidth: 1,
    gap: 7, padding: 15,
  },
  recordHeading: { flexDirection: 'row', justifyContent: 'space-between' },
  recordKind: { color: '#70e1b2', fontSize: 10, fontWeight: '800', textTransform: 'uppercase' },
  recordSource: { color: '#667d91', fontSize: 11 },
  recordTitle: { color: '#f1f5f9', fontSize: 16, fontWeight: '700' },
  recordDetail: { color: '#8fa2b3', fontSize: 13, lineHeight: 18 },
});
