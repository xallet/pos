import { useEffect, useState } from 'react';
import { Alert, Pressable, StyleSheet, Text, View } from 'react-native';
import * as DocumentPicker from 'expo-document-picker';
import QRCode from 'react-native-qrcode-svg';
import type { NativeNearbySnapshot } from '@/modules/xallet-nearby-server';
import {
  approveMobileNearbyPeer,
  canHostNearby,
  getMobileNearbySnapshot,
  offerMobileNearbyFile,
  startMobileNearbyHost,
  stopMobileNearbyHost,
} from '@/services/nearby-host';

export default function NearbyHost() {
  const [snapshot, setSnapshot] = useState<NativeNearbySnapshot>({ peers: [], files: [] });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const supported = canHostNearby();
  const active = snapshot.session && !['closed', 'expired'].includes(snapshot.session.state);

  useEffect(() => {
    if (!active) return;
    const refresh = () => getMobileNearbySnapshot().then(setSnapshot).catch((cause) => setError(messageFrom(cause)));
    refresh();
    const timer = setInterval(refresh, 2000);
    return () => clearInterval(timer);
  }, [active, snapshot.session?.id]);

  async function start() {
    setBusy(true); setError('');
    try {
      const session = await startMobileNearbyHost();
      setSnapshot({ session, peers: [], files: [] });
    } catch (cause) { setError(messageFrom(cause)); }
    finally { setBusy(false); }
  }

  async function stop() {
    setBusy(true);
    try { await stopMobileNearbyHost(); setSnapshot({ peers: [], files: [] }); }
    catch (cause) { setError(messageFrom(cause)); }
    finally { setBusy(false); }
  }

  async function approve(peerId: string, value: boolean) {
    setBusy(true);
    try { await approveMobileNearbyPeer(peerId, value); setSnapshot(await getMobileNearbySnapshot()); }
    catch (cause) { setError(messageFrom(cause)); }
    finally { setBusy(false); }
  }

  async function offer() {
    const result = await DocumentPicker.getDocumentAsync({ type: '*/*', copyToCacheDirectory: true });
    if (result.canceled) return;
    setBusy(true);
    try { await offerMobileNearbyFile(result.assets[0]); setSnapshot(await getMobileNearbySnapshot()); }
    catch (cause) { setError(messageFrom(cause)); }
    finally { setBusy(false); }
  }

  if (!supported) {
    return <View style={styles.card}><Text style={styles.title}>Android development build required</Text><Text style={styles.body}>Phone-hosted sharing uses Xallet’s native streaming server. Rebuild the Android app after adding the local module; Expo Go cannot load it.</Text></View>;
  }

  if (!active || !snapshot.session) {
    return <View style={styles.card}><Text style={styles.title}>Share from this phone</Text><Text style={styles.body}>Start a private local server, then let a desktop or browser scan this phone’s QR code.</Text><Pressable style={styles.primary} onPress={start} disabled={busy}><Text style={styles.primaryText}>{busy ? 'Starting…' : 'Start mobile session'}</Text></Pressable>{error ? <Text style={styles.error}>{error}</Text> : null}</View>;
  }

  const address = snapshot.session.addresses[0];
  return <View style={styles.stack}>
    <View style={styles.card}>
      <View style={styles.heading}><View><Text style={styles.eyebrow}>MOBILE HOST</Text><Text style={styles.title}>{snapshot.session.state}</Text></View><Pressable onPress={stop} disabled={busy}><Text style={styles.stop}>Stop</Text></Pressable></View>
      {address ? <View style={styles.qr}><QRCode value={address} size={210} backgroundColor="#ffffff" color="#081018" /></View> : null}
      <Text style={styles.code}>{snapshot.session.code}</Text>
      <Text selectable style={styles.address}>{address || 'Connect this phone to a private Wi-Fi network or hotspot.'}</Text>
      <Text style={styles.body}>Open this link from a desktop on the same network, then approve it below.</Text>
    </View>
    <View style={styles.card}><Text style={styles.title}>Devices</Text>{snapshot.peers.length === 0 ? <Text style={styles.body}>Waiting for a desktop or browser.</Text> : snapshot.peers.map((peer) => <View style={styles.row} key={peer.id}><View style={styles.meta}><Text style={styles.name}>{peer.displayName}</Text><Text style={styles.detail}>{peer.platform} · {peer.state}</Text></View>{peer.state === 'pending' && <View style={styles.actions}><Pressable style={styles.smallPrimary} onPress={() => approve(peer.id, true)} disabled={busy}><Text style={styles.smallPrimaryText}>Approve</Text></Pressable><Pressable style={styles.small} onPress={() => approve(peer.id, false)} disabled={busy}><Text style={styles.smallText}>Reject</Text></Pressable></View>}</View>)}</View>
    <View style={styles.card}><View style={styles.heading}><Text style={styles.title}>Session files</Text><Pressable style={styles.smallPrimary} onPress={offer} disabled={busy}><Text style={styles.smallPrimaryText}>Add file</Text></Pressable></View>{snapshot.files.length === 0 ? <Text style={styles.body}>No files transferred or offered yet.</Text> : snapshot.files.map((file) => <View style={styles.row} key={file.id}><View style={styles.meta}><Text style={styles.name}>{file.name}</Text><Text style={styles.detail}>{formatBytes(file.size)} · {file.ownerPeerId ? 'Received' : 'Offered by phone'}</Text></View></View>)}</View>
    {error ? <Text style={styles.error}>{error}</Text> : null}
  </View>;
}

function messageFrom(value: unknown) { return value instanceof Error ? value.message : 'Mobile hosting failed.'; }
function formatBytes(value: number) { if (value < 1024) return `${value} B`; if (value < 1048576) return `${(value / 1024).toFixed(1)} KB`; return `${(value / 1048576).toFixed(1)} MB`; }

const styles = StyleSheet.create({
  stack: { gap: 14 }, card: { backgroundColor: '#101d2a', borderColor: '#294156', borderWidth: 1, borderRadius: 18, padding: 20, gap: 14 }, heading: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' }, eyebrow: { color: '#70e1b2', fontSize: 11, fontWeight: '800', letterSpacing: 1.2 }, title: { color: '#f5f8fc', fontSize: 20, fontWeight: '800' }, body: { color: '#aab8c7', fontSize: 15, lineHeight: 22 }, primary: { backgroundColor: '#70e1b2', padding: 14, borderRadius: 12, alignItems: 'center' }, primaryText: { color: '#07120e', fontWeight: '800' }, stop: { color: '#ff9ba5', fontWeight: '800' }, qr: { alignSelf: 'center', backgroundColor: '#fff', padding: 12, borderRadius: 16 }, code: { color: '#fff', textAlign: 'center', fontSize: 27, fontWeight: '900', letterSpacing: 5 }, address: { color: '#8fa2b3', fontSize: 11, textAlign: 'center' }, row: { flexDirection: 'row', alignItems: 'center', paddingVertical: 10, borderTopColor: '#294156', borderTopWidth: 1 }, meta: { flex: 1 }, name: { color: '#eef2ff', fontWeight: '700' }, detail: { color: '#8fa2b3', fontSize: 12, marginTop: 3 }, actions: { flexDirection: 'row', gap: 7 }, smallPrimary: { backgroundColor: '#70e1b2', borderRadius: 9, paddingHorizontal: 11, paddingVertical: 8 }, smallPrimaryText: { color: '#07120e', fontWeight: '800', fontSize: 12 }, small: { backgroundColor: '#263d50', borderRadius: 9, paddingHorizontal: 11, paddingVertical: 8 }, smallText: { color: '#eef2ff', fontWeight: '800', fontSize: 12 }, error: { color: '#ff9ba5', lineHeight: 20 },
});
