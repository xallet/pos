import { useCallback, useEffect, useRef, useState } from 'react';
import { Alert, FlatList, Pressable, SafeAreaView, ScrollView, StyleSheet, Text, TextInput, View } from 'react-native';
import { CameraView, useCameraPermissions } from 'expo-camera';
import * as DocumentPicker from 'expo-document-picker';
import type { XalletNearbyFile, XalletNearbyPeer } from '@xallet/runtime-core';
import {
  downloadNearbyFile,
  getNearbyStatus,
  joinNearby,
  listNearbyFiles,
  NearbyConnection,
  uploadNearbyFile,
} from '@/services/nearby';
import NearbyHost from '@/components/NearbyHost';

type Transfer = { fileId: string; direction: 'upload' | 'download'; progress: number; message?: string };

export default function NearbyScreen() {
  const [permission, requestPermission] = useCameraPermissions();
  const [scanning, setScanning] = useState(false);
  const [joining, setJoining] = useState(false);
  const [manualLink, setManualLink] = useState('');
  const [connection, setConnection] = useState<NearbyConnection | null>(null);
  const [peer, setPeer] = useState<XalletNearbyPeer | null>(null);
  const [files, setFiles] = useState<XalletNearbyFile[]>([]);
  const [transfer, setTransfer] = useState<Transfer | null>(null);
  const [error, setError] = useState('');
  const [mode, setMode] = useState<'join' | 'host'>('join');
  const joiningRef = useRef(false);

  const refreshFiles = useCallback(async (active: NearbyConnection) => {
    setFiles(await listNearbyFiles(active));
  }, []);

  useEffect(() => {
    if (!connection || peer?.state === 'rejected') return;
    let cancelled = false;
    const poll = async () => {
      try {
        const status = await getNearbyStatus(connection);
        if (cancelled) return;
        setPeer(status.peer);
        setError('');
        if (status.peer.state === 'approved') await refreshFiles(connection);
      } catch (cause) {
        if (!cancelled) setError(messageFrom(cause));
      }
    };
    poll();
    const timer = setInterval(poll, 2000);
    return () => { cancelled = true; clearInterval(timer); };
  }, [connection, peer?.state, refreshFiles]);

  async function connect(link: string) {
    if (joiningRef.current) return;
    joiningRef.current = true;
    setJoining(true); setScanning(false); setError('');
    try {
      const next = await joinNearby(link);
      setConnection(next); setPeer(next.peer); setManualLink('');
    } catch (cause) { setError(messageFrom(cause)); }
    finally { joiningRef.current = false; setJoining(false); }
  }

  async function openScanner() {
    if (!permission?.granted) {
      const result = await requestPermission();
      if (!result.granted) { setError('Camera permission is required to scan a Nearby QR code.'); return; }
    }
    setScanning(true); setError('');
  }

  async function chooseAndSend() {
    if (!connection) return;
    const result = await DocumentPicker.getDocumentAsync({ type: '*/*', copyToCacheDirectory: true, multiple: false });
    if (result.canceled) return;
    const asset = result.assets[0];
    setTransfer({ fileId: asset.uri, direction: 'upload', progress: 0 }); setError('');
    try {
      await uploadNearbyFile(connection, asset, (progress) => setTransfer({ fileId: asset.uri, direction: 'upload', progress }));
      setTransfer({ fileId: asset.uri, direction: 'upload', progress: 1, message: 'Sent successfully' });
      await refreshFiles(connection);
    } catch (cause) { setTransfer(null); setError(messageFrom(cause)); }
  }

  async function download(file: XalletNearbyFile) {
    if (!connection) return;
    setTransfer({ fileId: file.id, direction: 'download', progress: 0 }); setError('');
    try {
      const uri = await downloadNearbyFile(connection, file, (progress) => setTransfer({ fileId: file.id, direction: 'download', progress }));
      setTransfer({ fileId: file.id, direction: 'download', progress: 1, message: 'Saved to Nearby Inbox' });
      Alert.alert('Download complete', `${file.name} was saved to the Xallet Nearby Inbox.`, [{ text: 'OK' }]);
      return uri;
    } catch (cause) { setTransfer(null); setError(messageFrom(cause)); }
  }

  function disconnect() {
    setConnection(null); setPeer(null); setFiles([]); setTransfer(null); setError('');
  }

  if (scanning) {
    return <View style={styles.scanner}><CameraView style={StyleSheet.absoluteFill} barcodeScannerSettings={{ barcodeTypes: ['qr'] }} onBarcodeScanned={({ data }) => connect(data)} /><View style={styles.scanOverlay}><Text style={styles.scanTitle}>Scan the Xallet Desktop QR</Text><View style={styles.scanFrame} /><Pressable style={styles.secondaryButton} onPress={() => setScanning(false)}><Text style={styles.secondaryButtonText}>Cancel</Text></Pressable></View></View>;
  }

  if (mode === 'host') {
    return <SafeAreaView style={styles.safe}><ScrollView style={styles.container} contentContainerStyle={styles.content}><View style={styles.header}><View><Text style={styles.eyebrow}>QUICK SHARE</Text><Text style={styles.title}>Nearby</Text></View></View><View style={styles.modeTabs}><Pressable style={styles.modeButton} onPress={() => setMode('join')}><Text style={styles.modeText}>Join device</Text></Pressable><Pressable style={[styles.modeButton, styles.modeActive]}><Text style={[styles.modeText, styles.modeActiveText]}>Host here</Text></Pressable></View><NearbyHost /></ScrollView></SafeAreaView>;
  }

  return (
    <SafeAreaView style={styles.safe}><FlatList
      style={styles.container}
      contentContainerStyle={styles.content}
      data={peer?.state === 'approved' ? files : []}
      keyExtractor={(item) => item.id}
      ListHeaderComponent={<>
        <View style={styles.header}><View><Text style={styles.eyebrow}>QUICK SHARE</Text><Text style={styles.title}>Nearby</Text></View>{connection && <Pressable onPress={disconnect}><Text style={styles.disconnect}>Disconnect</Text></Pressable>}</View>
        {!connection && <View style={styles.modeTabs}><Pressable style={[styles.modeButton, styles.modeActive]}><Text style={[styles.modeText, styles.modeActiveText]}>Join device</Text></Pressable><Pressable style={styles.modeButton} onPress={() => setMode('host')}><Text style={styles.modeText}>Host here</Text></Pressable></View>}
        {!connection ? <View style={styles.card}><Text style={styles.cardTitle}>Connect to Xallet Desktop</Text><Text style={styles.body}>Scan the QR shown in the desktop Nearby view, or paste its local connection link.</Text><Pressable style={styles.primaryButton} onPress={openScanner}><Text style={styles.primaryButtonText}>Scan QR code</Text></Pressable><TextInput value={manualLink} onChangeText={setManualLink} style={styles.input} autoCapitalize="none" autoCorrect={false} placeholder="http://192.168…/#…" placeholderTextColor="#728092" /><Pressable style={styles.secondaryButton} disabled={!manualLink || joining} onPress={() => connect(manualLink)}><Text style={styles.secondaryButtonText}>{joining ? 'Connecting…' : 'Connect with link'}</Text></Pressable></View>
        : <View style={styles.card}><View style={styles.statusRow}><View style={[styles.dot, peer?.state === 'approved' ? styles.approved : peer?.state === 'rejected' ? styles.rejected : styles.pending]} /><Text style={styles.cardTitle}>{peer?.state === 'approved' ? 'Connected' : peer?.state === 'rejected' ? 'Connection rejected' : 'Waiting for approval'}</Text></View><Text style={styles.body}>{peer?.state === 'approved' ? 'This phone can exchange files with the desktop for this temporary session.' : peer?.state === 'rejected' ? 'The desktop declined this connection.' : 'Approve Xallet Mobile in the desktop Nearby view.'}</Text>{peer?.state === 'approved' && <Pressable style={styles.primaryButton} onPress={chooseAndSend} disabled={!!transfer && transfer.progress < 1}><Text style={styles.primaryButtonText}>Choose file to send</Text></Pressable>}{transfer && <View style={styles.progressWrap}><View style={[styles.progress, { width: `${Math.round(transfer.progress * 100)}%` }]} /><Text style={styles.progressText}>{transfer.message || `${transfer.direction === 'upload' ? 'Sending' : 'Receiving'} ${Math.round(transfer.progress * 100)}%`}</Text></View>}</View>}
        {error ? <Text style={styles.error}>{error}</Text> : null}
        {peer?.state === 'approved' && <Text style={styles.sectionTitle}>Session files</Text>}
      </>}
      renderItem={({ item }) => <View style={styles.fileRow}><View style={styles.fileMeta}><Text style={styles.fileName}>{item.name}</Text><Text style={styles.fileSize}>{formatBytes(item.size)} · {item.ownerPeerId ? 'Sent from this phone' : 'Shared by desktop'}</Text></View>{!item.ownerPeerId && <Pressable style={styles.downloadButton} onPress={() => download(item)} disabled={!!transfer && transfer.progress < 1}><Text style={styles.downloadText}>Download</Text></Pressable>}</View>}
      ListEmptyComponent={peer?.state === 'approved' ? <Text style={styles.empty}>No files are available yet.</Text> : null}
    /></SafeAreaView>
  );
}

function messageFrom(value: unknown) { return value instanceof Error ? value.message : 'Nearby sharing failed.'; }
function formatBytes(value: number) { if (value < 1024) return `${value} B`; if (value < 1048576) return `${(value / 1024).toFixed(1)} KB`; return `${(value / 1048576).toFixed(1)} MB`; }

const styles = StyleSheet.create({
  safe: { flex: 1, backgroundColor: '#081018' }, container: { flex: 1 }, content: { padding: 20, paddingBottom: 80 },
  header: { flexDirection: 'row', alignItems: 'center', justifyContent: 'space-between', marginBottom: 22 }, eyebrow: { color: '#70e1b2', fontSize: 12, fontWeight: '800', letterSpacing: 1.4 }, title: { color: '#f5f8fc', fontSize: 34, fontWeight: '800' }, disconnect: { color: '#ff9ba5', fontWeight: '700' },
  card: { backgroundColor: '#101d2a', borderColor: '#294156', borderWidth: 1, borderRadius: 18, padding: 20, gap: 14 }, cardTitle: { color: '#f5f8fc', fontSize: 20, fontWeight: '800' }, body: { color: '#aab8c7', fontSize: 15, lineHeight: 22 },
  primaryButton: { backgroundColor: '#70e1b2', borderRadius: 12, padding: 14, alignItems: 'center' }, primaryButtonText: { color: '#07120e', fontWeight: '800' }, secondaryButton: { backgroundColor: '#263d50', borderRadius: 12, padding: 14, alignItems: 'center' }, secondaryButtonText: { color: '#eef2ff', fontWeight: '800' }, input: { backgroundColor: '#0b1620', borderColor: '#365169', borderWidth: 1, borderRadius: 12, padding: 14, color: '#eef2ff' },
  statusRow: { flexDirection: 'row', alignItems: 'center', gap: 10 }, dot: { width: 10, height: 10, borderRadius: 5 }, approved: { backgroundColor: '#70e1b2' }, pending: { backgroundColor: '#f5c65b' }, rejected: { backgroundColor: '#ff7d88' },
  sectionTitle: { color: '#f5f8fc', fontSize: 18, fontWeight: '800', marginTop: 26, marginBottom: 10 }, fileRow: { flexDirection: 'row', alignItems: 'center', backgroundColor: '#101d2a', borderRadius: 13, padding: 14, marginBottom: 9 }, fileMeta: { flex: 1, marginRight: 10 }, fileName: { color: '#eef2ff', fontWeight: '700' }, fileSize: { color: '#8fa2b3', fontSize: 12, marginTop: 4 }, downloadButton: { backgroundColor: '#263d50', borderRadius: 9, paddingHorizontal: 12, paddingVertical: 9 }, downloadText: { color: '#70e1b2', fontWeight: '800' }, empty: { color: '#8fa2b3', textAlign: 'center', marginTop: 20 }, error: { color: '#ff9ba5', marginTop: 14, lineHeight: 20 },
  progressWrap: { height: 24, backgroundColor: '#263d50', borderRadius: 12, overflow: 'hidden', justifyContent: 'center' }, progress: { ...StyleSheet.absoluteFillObject, backgroundColor: '#267b60' }, progressText: { color: '#fff', textAlign: 'center', fontSize: 12, fontWeight: '700' },
  modeTabs: { flexDirection: 'row', backgroundColor: '#101d2a', borderRadius: 12, padding: 4, marginBottom: 14 }, modeButton: { flex: 1, alignItems: 'center', padding: 10, borderRadius: 9 }, modeActive: { backgroundColor: '#263d50' }, modeText: { color: '#8fa2b3', fontWeight: '700' }, modeActiveText: { color: '#70e1b2' },
  scanner: { flex: 1, backgroundColor: '#000' }, scanOverlay: { flex: 1, alignItems: 'center', justifyContent: 'space-between', padding: 48, backgroundColor: 'rgba(0,0,0,.25)' }, scanTitle: { marginTop: 40, color: '#fff', fontSize: 20, fontWeight: '800', textAlign: 'center' }, scanFrame: { width: 260, height: 260, borderColor: '#70e1b2', borderWidth: 3, borderRadius: 24 },
});
