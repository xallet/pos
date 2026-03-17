import React, { useState, useRef, useEffect } from 'react';
import { StyleSheet, Text, View, TouchableOpacity, ActivityIndicator, Alert, FlatList } from 'react-native';
import { CameraView, useCameraPermissions } from 'expo-camera';
import * as Location from 'expo-location';
import * as ImagePicker from 'expo-image-picker';
import { IconSymbol } from '@/components/ui/icon-symbol';
import { useRouter } from 'expo-router';
import { createPin, uploadPinVideo, fetchPendingPins, Pin } from '@/services/api';

export default function CompassScreen() {
  const [permission, requestPermission] = useCameraPermissions();
  const [recording, setRecording] = useState(false);
  const [processing, setProcessing] = useState(false);
  const [pendingPins, setPendingPins] = useState<Pin[]>([]);
  const [selectedPinId, setSelectedPinId] = useState<string | null>(null);
  const [isPrivate, setIsPrivate] = useState(false);
  const cameraRef = useRef<CameraView>(null);
  const router = useRouter();

  useEffect(() => {
    loadPendingPins();
  }, []);

  const loadPendingPins = async () => {
    const pins = await fetchPendingPins();
    setPendingPins(pins);
  };

  if (!permission) {
    return <View />;
  }

  if (!permission.granted) {
    return (
      <View style={styles.container}>
        <Text style={styles.message}>We need your permission to show the camera</Text>
        <TouchableOpacity onPress={requestPermission} style={styles.button}>
          <Text style={styles.buttonText}>Grant Permission</Text>
        </TouchableOpacity>
      </View>
    );
  }

  const handlePinNow = async () => {
    try {
      setProcessing(true);
      let { status } = await Location.requestForegroundPermissionsAsync();
      if (status !== 'granted') {
        Alert.alert('Permission denied', 'Location permission is required to pin this place.');
        return;
      }

      const location = await Location.getCurrentPositionAsync({});
      const pinId = await createPin(location.coords.latitude, location.coords.longitude, isPrivate);

      if (pinId) {
          Alert.alert("Pinned!", "Location locked. You have 24h to upload proof.", [
              { text: "Record Now", onPress: () => setSelectedPinId(pinId) },
              { text: "Later", onPress: () => {
                  setSelectedPinId(null);
                  loadPendingPins();
              }}
          ]);
      }
    } catch (error) {
      console.error('Pin failed:', error);
      Alert.alert('Error', 'Could not pin location.');
    } finally {
      setProcessing(false);
    }
  };

  const handleUpload = async (videoUri: string) => {
    if (!selectedPinId) return;

    try {
      setProcessing(true);
      const success = await uploadPinVideo(selectedPinId, videoUri);

      if (success) {
          Alert.alert("Success", "Proof uploaded successfully!");
          setSelectedPinId(null);
          loadPendingPins();
      } else {
          Alert.alert("Error", "Upload failed.");
      }
    } catch (e) {
      console.error("Upload failed", e);
    } finally {
      setProcessing(false);
    }
  };

  const handleRecord = async () => {
    if (cameraRef.current) {
      try {
        setRecording(true);
        const video = await cameraRef.current.recordAsync({ maxDuration: 60 });
        setRecording(false);
        if (video) await handleUpload(video.uri);
      } catch (e) {
        console.error("Recording error", e);
        setRecording(false);
      }
    }
  };

  const handlePickFromGallery = async () => {
    try {
        const result = await ImagePicker.launchImageLibraryAsync({
            mediaTypes: ['videos'],
            allowsEditing: true,
            quality: 1,
        });

        if (!result.canceled && result.assets && result.assets.length > 0) {
            await handleUpload(result.assets[0].uri);
        }
    } catch (e) {
        console.error("Picker error", e);
    }
  };

  const renderPendingItem = ({ item }: { item: Pin }) => {
    const timeLeft = new Date(item.expires_at).getTime() - new Date().getTime();
    const hoursLeft = Math.max(0, Math.floor(timeLeft / (1000 * 60 * 60)));

    return (
        <TouchableOpacity 
            style={[styles.pinItem, selectedPinId === item.id && styles.selectedPin]} 
            onPress={() => setSelectedPinId(item.id)}
        >
            <View>
                <Text style={styles.pinTitle}>Pending Pin</Text>
                <Text style={styles.pinTime}>{hoursLeft}h remaining</Text>
            </View>
            <IconSymbol name="camera.fill" size={24} color={selectedPinId === item.id ? "#fff" : "#007AFF"} />
        </TouchableOpacity>
    );
  };

  return (
    <View style={styles.container}>
      <CameraView style={styles.camera} ref={cameraRef} mode="video">
        <View style={styles.overlay}>
            <View style={styles.header}>
                <Text style={styles.title}>Compass</Text>
                {selectedPinId ? (
                    <View style={styles.activeSelection}>
                        <Text style={styles.activeText}>Uploading proof for selected pin</Text>
                        <TouchableOpacity onPress={() => setSelectedPinId(null)}>
                            <Text style={styles.cancelText}>Cancel</Text>
                        </TouchableOpacity>
                    </View>
                ) : (
                    <Text style={styles.subtitle}>Verify Presence</Text>
                )}
            </View>

            <View style={styles.centerContainer}>
                {!selectedPinId && (
                    <View style={styles.listContainer}>
                        <Text style={styles.listHeader}>Your Pending Pins</Text>
                        <FlatList
                            data={pendingPins}
                            renderItem={renderPendingItem}
                            keyExtractor={item => item.id}
                            style={styles.list}
                            ListEmptyComponent={<Text style={styles.emptyText}>No pending pins. Pin a location first!</Text>}
                        />
                    </View>
                )}
            </View>

            <View style={styles.footer}>
                {!selectedPinId && (
                    <TouchableOpacity 
                        style={[styles.privacyToggle, isPrivate && styles.privacyToggleActive]} 
                        onPress={() => setIsPrivate(!isPrivate)}
                    >
                        <IconSymbol name="eye.fill" size={20} color={isPrivate ? "#fff" : "#ccc"} />
                        <Text style={[styles.privacyText, isPrivate && styles.privacyTextActive]}>
                            {isPrivate ? "Private Pin" : "Public Pin"}
                        </Text>
                    </TouchableOpacity>
                )}
                <View style={styles.controls}>
                    {selectedPinId ? (
                        <>
                            <TouchableOpacity style={styles.galleryButton} onPress={handlePickFromGallery} disabled={processing || recording}>
                                <IconSymbol name="photo.fill" size={30} color="#fff" />
                            </TouchableOpacity>

                            <TouchableOpacity style={[styles.recordButton, recording && styles.recording]} onPress={handleRecord} disabled={processing || recording}>
                                {processing ? <ActivityIndicator color="#fff" /> : <IconSymbol name="camera.fill" size={40} color="#fff" />}
                            </TouchableOpacity>
                            
                            <View style={styles.placeholder} />
                        </>
                    ) : (
                        <TouchableOpacity style={styles.pinButton} onPress={handlePinNow} disabled={processing}>
                            {processing ? <ActivityIndicator color="#fff" /> : (
                                <>
                                    <IconSymbol name="location.fill" size={40} color="#fff" />
                                    <Text style={styles.pinButtonText}>Pin Location</Text>
                                </>
                            )}
                        </TouchableOpacity>
                    )}
                </View>
                <Text style={styles.instruction}>
                    {recording ? "Recording..." : processing ? "Processing..." : selectedPinId ? "Record proof for this pin" : "Pin your current location to start"}
                </Text>
            </View>
        </View>
      </CameraView>
    </View>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1, backgroundColor: '#000' },
  message: { textAlign: 'center', paddingBottom: 10, color: '#fff' },
  camera: { flex: 1 },
  overlay: { flex: 1, backgroundColor: 'rgba(0,0,0,0.4)', justifyContent: 'space-between', padding: 20 },
  header: { alignItems: 'center', marginTop: 40 },
  title: { fontSize: 32, fontWeight: 'bold', color: '#fff', textShadowRadius: 10, textShadowColor: '#000' },
  subtitle: { fontSize: 16, color: '#eee' },
  activeSelection: { alignItems: 'center', backgroundColor: 'rgba(0,122,255,0.8)', padding: 10, borderRadius: 10, marginTop: 10 },
  activeText: { color: '#fff', fontWeight: 'bold' },
  cancelText: { color: '#fff', textDecorationLine: 'underline', marginTop: 5 },
  centerContainer: { flex: 1, justifyContent: 'center' },
  listContainer: { backgroundColor: 'rgba(255,255,255,0.1)', borderRadius: 20, padding: 15, maxHeight: 300 },
  listHeader: { color: '#fff', fontWeight: 'bold', marginBottom: 10, fontSize: 18 },
  list: { width: '100%' },
  pinItem: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center', backgroundColor: 'rgba(255,255,255,0.9)', padding: 15, borderRadius: 12, marginBottom: 10 },
  selectedPin: { backgroundColor: '#007AFF', borderColor: '#fff', borderWidth: 2 },
  pinTitle: { fontWeight: 'bold', color: '#000' },
  pinTime: { fontSize: 12, color: '#666' },
  emptyText: { color: '#ccc', textAlign: 'center', marginTop: 20 },
  footer: { alignItems: 'center', marginBottom: 20 },
  privacyToggle: { flexDirection: 'row', alignItems: 'center', backgroundColor: 'rgba(255,255,255,0.2)', paddingHorizontal: 15, paddingVertical: 8, borderRadius: 20, marginBottom: 15, gap: 8 },
  privacyToggleActive: { backgroundColor: '#5856D6' },
  privacyText: { color: '#ccc', fontWeight: '600' },
  privacyTextActive: { color: '#fff' },
  controls: { flexDirection: 'row', alignItems: 'center', justifyContent: 'space-around', width: '100%', marginBottom: 20 },
  pinButton: { backgroundColor: '#007AFF', flexDirection: 'row', alignItems: 'center', paddingHorizontal: 30, paddingVertical: 15, borderRadius: 40, gap: 10 },
  pinButtonText: { color: '#fff', fontSize: 20, fontWeight: 'bold' },
  recordButton: { width: 80, height: 80, borderRadius: 40, backgroundColor: '#ff3b30', justifyContent: 'center', alignItems: 'center', borderWidth: 4, borderColor: '#fff' },
  galleryButton: { width: 50, height: 50, borderRadius: 25, backgroundColor: 'rgba(255,255,255,0.3)', justifyContent: 'center', alignItems: 'center' },
  placeholder: { width: 50 },
  recording: { backgroundColor: '#ff0000', transform: [{ scale: 1.1 }] },
  button: { backgroundColor: '#007AFF', padding: 15, borderRadius: 10, alignSelf: 'center' },
  buttonText: { color: '#fff', fontWeight: 'bold' },
  instruction: { color: '#fff', marginTop: 10, fontWeight: '500', textAlign: 'center' },
});
