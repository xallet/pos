import React, { useState, useEffect } from 'react';
import { StyleSheet, Text, View, TouchableOpacity, FlatList, ActivityIndicator, Alert } from 'react-native';
import * as Location from 'expo-location';
import { Audio } from 'expo-av';
import { IconSymbol } from '@/components/ui/icon-symbol';
import { scanRadar, Asset } from '@/services/api';

export default function RadarScreen() {
  const [scanning, setScanning] = useState(false);
  const [recording, setRecording] = useState<Audio.Recording | null>(null);
  const [results, setResults] = useState<Asset[]>([]);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [micPermission, setMicPermission] = useState(false);

  useEffect(() => {
    (async () => {
      const { status } = await Audio.requestPermissionsAsync();
      setMicPermission(status === 'granted');
    })();
  }, []);

  const startScanning = async () => {
    setScanning(true);
    setErrorMsg(null);
    
    try {
      // 1. Get Location
      let { status: locStatus } = await Location.requestForegroundPermissionsAsync();
      if (locStatus !== 'granted') {
        setErrorMsg('Location permission required');
        setScanning(false);
        return;
      }
      let location = await Location.getCurrentPositionAsync({});

      // 2. Start Audio Capture (for Shazam identification)
      if (micPermission) {
        await Audio.setAudioModeAsync({
          allowsRecordingIOS: true,
          playsInSilentModeIOS: true,
        });

        const { recording } = await Audio.Recording.createAsync(
          Audio.RecordingOptionsPresets.HIGH_QUALITY
        );
        setRecording(recording);
        
        // Let it "listen" for 5 seconds for the Shazam effect
        setTimeout(() => stopScanning(location.coords.latitude, location.coords.longitude), 5000);
      } else {
        // If no mic, just do location scan
        const data = await scanRadar(location.coords.latitude, location.coords.longitude);
        setResults(data);
        setScanning(false);
      }

    } catch (error) {
      console.error('Scan failed:', error);
      setErrorMsg('Radar malfunction. Try again.');
      setScanning(false);
    }
  };

  const stopScanning = async (lat: number, lng: number) => {
    try {
      if (recording) {
        await recording.stopAndUnloadAsync();
        const uri = recording.getURI();
        console.log('Audio captured for identification:', uri);
        // TODO: Send uri to Shazam Identification Service
        setRecording(null);
      }

      // Fetch nearby assets and pins
      const data = await scanRadar(lat, lng);
      setResults(data);
      
      if (data.length > 0) {
          Alert.alert("Identification Complete", `Found ${data.length} items matching your surroundings.`);
      }
    } catch (e) {
      console.error(e);
    } finally {
      setScanning(false);
    }
  };

  const renderItem = ({ item }: { item: Asset }) => (
    <View style={styles.itemCard}>
      <View style={styles.itemInfo}>
        <Text style={styles.itemName}>{item.name}</Text>
        <Text style={styles.itemDesc} numberOfLines={2}>{item.description}</Text>
      </View>
      <View style={styles.badge}>
          <Text style={styles.badgeText}>Nearby</Text>
      </View>
    </View>
  );

  return (
    <View style={styles.container}>
      <View style={styles.header}>
        <Text style={styles.title}>Radar</Text>
        <Text style={styles.subtitle}>Listening & Scanning surroundings...</Text>
      </View>

      <View style={styles.scanSection}>
        <TouchableOpacity 
          style={[styles.scanButton, scanning && styles.scanningActive]} 
          onPress={startScanning}
          disabled={scanning}
        >
          {scanning ? (
            <View style={styles.pulseContainer}>
                <ActivityIndicator color="#fff" size="large" />
                <IconSymbol name="mic.fill" size={30} color="#fff" style={styles.micIcon} />
            </View>
          ) : (
            <IconSymbol name="radar.fill" size={60} color="#fff" />
          )}
        </TouchableOpacity>
        <Text style={styles.scanText}>
          {scanning ? "Identifying audio and location..." : "Tap to activate Radar"}
        </Text>
      </View>

      <View style={styles.resultsSection}>
        <Text style={styles.resultsTitle}>Discovered items</Text>
        {errorMsg && <Text style={styles.errorText}>{errorMsg}</Text>}
        <FlatList
          data={results}
          keyExtractor={(item) => item.id}
          renderItem={renderItem}
          contentContainerStyle={styles.listContent}
          ListEmptyComponent={
            !scanning && !errorMsg ? (
              <Text style={styles.emptyText}>Radar clear. Head to a drop zone to scan!</Text>
            ) : null
          }
        />
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1, backgroundColor: '#000', paddingTop: 60 },
  header: { paddingHorizontal: 20, marginBottom: 30 },
  title: { fontSize: 34, fontWeight: 'bold', color: '#fff' },
  subtitle: { fontSize: 16, color: '#aaa' },
  scanSection: { alignItems: 'center', justifyContent: 'center', height: 250 },
  scanButton: {
    width: 140,
    height: 140,
    borderRadius: 70,
    backgroundColor: '#FF3B30',
    justifyContent: 'center',
    alignItems: 'center',
    shadowColor: '#FF3B30',
    shadowOffset: { width: 0, height: 0 },
    shadowOpacity: 0.8,
    shadowRadius: 30,
    elevation: 15,
  },
  scanningActive: { backgroundColor: '#FF2D55', transform: [{ scale: 1.1 }] },
  pulseContainer: { alignItems: 'center', justifyContent: 'center' },
  micIcon: { position: 'absolute' },
  scanText: { marginTop: 30, fontSize: 16, fontWeight: '600', color: '#FF3B30', letterSpacing: 1, textTransform: 'uppercase' },
  resultsSection: { flex: 1, backgroundColor: '#111', borderTopLeftRadius: 30, borderTopRightRadius: 30, paddingHorizontal: 20, marginTop: 20 },
  resultsTitle: { fontSize: 18, fontWeight: 'bold', color: '#fff', marginVertical: 20 },
  listContent: { paddingBottom: 20 },
  itemCard: { flexDirection: 'row', alignItems: 'center', padding: 20, backgroundColor: '#222', borderRadius: 16, marginBottom: 12 },
  itemInfo: { flex: 1 },
  itemName: { fontSize: 17, fontWeight: 'bold', color: '#fff', marginBottom: 4 },
  itemDesc: { fontSize: 14, color: '#999' },
  badge: { backgroundColor: 'rgba(255,59,48,0.2)', paddingHorizontal: 10, paddingVertical: 4, borderRadius: 10 },
  badgeText: { color: '#FF3B30', fontSize: 10, fontWeight: 'bold' },
  emptyText: { textAlign: 'center', color: '#555', marginTop: 40 },
  errorText: { color: '#FF3B30', textAlign: 'center', marginBottom: 10 },
});