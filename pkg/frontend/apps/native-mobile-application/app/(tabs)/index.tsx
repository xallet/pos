import React, { useEffect, useState } from 'react';
import { StyleSheet, View, Text, ActivityIndicator, TouchableOpacity, Modal } from 'react-native';
import * as Location from 'expo-location';
import { useLocalSearchParams } from 'expo-router';
import Map from '@/components/Map'; // Automatically resolves to .web.tsx or .tsx
import { fetchDiscovery, Asset, Pin } from '@/services/api';
import { IconSymbol } from '@/components/ui/icon-symbol';
import VideoPlayer from '@/components/VideoPlayer';

export default function HomeScreen() {
  const { lat, lng } = useLocalSearchParams<{ lat?: string; lng?: string }>();
  const [userLocation, setUserLocation] = useState<{ latitude: number; longitude: number } | null>(null);
  const [mapCenter, setMapCenter] = useState<{ latitude: number; longitude: number } | null>(null);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [assets, setAssets] = useState<Asset[]>([]);
  const [pins, setPins] = useState<Pin[]>([]);
  const [loading, setLoading] = useState(true);
  const [showPrivate, setShowPrivate] = useState(false);
  const [selectedPin, setSelectedPin] = useState<Pin | null>(null);
  const [activeVideoIndex, setActiveVideoIndex] = useState(0);

  // Helper to calculate distance in meters
  const getDistance = (lat1: number, lon1: number, lat2: number, lon2: number) => {
    const R = 6371e3; // metres
    const φ1 = lat1 * Math.PI / 180;
    const φ2 = lat2 * Math.PI / 180;
    const Δφ = (lat2 - lat1) * Math.PI / 180;
    const Δλ = (lon2 - lon1) * Math.PI / 180;

    const a = Math.sin(Δφ / 2) * Math.sin(Δφ / 2) +
      Math.cos(φ1) * Math.cos(φ2) *
      Math.sin(Δλ / 2) * Math.sin(Δλ / 2);
    const c = 2 * Math.atan2(Math.sqrt(a), Math.sqrt(1 - a));

    return R * c;
  };

  const isNearby = (assetLat: number, assetLng: number) => {
    if (!userLocation) return false;
    const dist = getDistance(userLocation.latitude, userLocation.longitude, assetLat, assetLng);
    return dist <= 250; // 250m radius
  };

  const handleAssetPress = (asset: Asset) => {
    if (isNearby(asset.lat, asset.lng)) {
      alert(`Interacting with ${asset.name}!`);
    } else {
      alert(`You are too far from ${asset.name} to interact.`);
    }
  };

  // Helper to get full video URL
  const getVideoUrl = (url: string) => {
      if (url.startsWith('http')) return url;
      const COMPASS_BASE = 'http://localhost:8083';
      return `${COMPASS_BASE}/${url}`;
  };

  useEffect(() => {
    (async () => {
      let { status } = await Location.requestForegroundPermissionsAsync();
      if (status !== 'granted') {
        setErrorMsg('Permission to access location was denied');
        setLoading(false);
        return;
      }

      const currentLocation = await Location.getCurrentPositionAsync({});
      setUserLocation({
        latitude: currentLocation.coords.latitude,
        longitude: currentLocation.coords.longitude,
      });

      // If URL params exist, observe that location; otherwise observe current location
      if (lat && lng) {
        setMapCenter({ latitude: parseFloat(lat), longitude: parseFloat(lng) });
      } else {
        setMapCenter({
          latitude: currentLocation.coords.latitude,
          longitude: currentLocation.coords.longitude,
        });
      }
      setLoading(false);
    })();
  }, [lat, lng]);

  // 2. Fetch Data when Observation Center or Filter changes
  useEffect(() => {
    if (mapCenter) {
      (async () => {
        const data = await fetchDiscovery(mapCenter.latitude, mapCenter.longitude, showPrivate);
        setAssets(data.assets);
        setPins(data.pins);
      })();
    }
  }, [mapCenter, showPrivate]);

  if (loading) {
    return (
      <View style={styles.centered}>
        <ActivityIndicator size="large" />
        <Text>Entering Portal...</Text>
      </View>
    );
  }

  return (
    <View style={styles.container}>
      <Map 
        latitude={mapCenter?.latitude || 0} 
        longitude={mapCenter?.longitude || 0} 
        assets={assets} 
        pins={pins}
        userLatitude={userLocation?.latitude}
        userLongitude={userLocation?.longitude}
        onRegionChange={(region) => {
            setMapCenter({
                latitude: region.latitude,
                longitude: region.longitude
            });
        }}
        onPinPress={(pin) => setSelectedPin(pin)}
        onAssetPress={handleAssetPress}
      />

      <Modal
        visible={!!selectedPin}
        animationType="slide"
        onRequestClose={() => {
            setSelectedPin(null);
            setActiveVideoIndex(0);
        }}
      >
        {selectedPin && selectedPin.videos && selectedPin.videos.length > 0 && (
            <VideoPlayer 
                videos={selectedPin.videos.map(v => ({ id: v.id, video_url: getVideoUrl(v.video_url) }))}
                initialIndex={activeVideoIndex}
                onClose={() => {
                    setSelectedPin(null);
                    setActiveVideoIndex(0);
                }} 
                onLike={(videoId) => Alert.alert("Liked!", "You liked this video proof.")}
                onSavePin={() => Alert.alert("Saved!", "This pin has been saved to your collection.")}
            />
        )}
      </Modal>

      <View style={styles.filterContainer}>
          <TouchableOpacity 
            style={[styles.filterButton, showPrivate && styles.filterButtonActive]} 
            onPress={() => setShowPrivate(!showPrivate)}
          >
              <IconSymbol name="eye.fill" size={20} color={showPrivate ? "#fff" : "#007AFF"} />
              <Text style={[styles.filterText, showPrivate && styles.filterTextActive]}>
                  {showPrivate ? "Showing All" : "Public Only"}
              </Text>
          </TouchableOpacity>
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  container: {
    flex: 1,
  },
  centered: {
    flex: 1,
    justifyContent: 'center',
    alignItems: 'center',
  },
  filterContainer: {
      position: 'absolute',
      top: 60,
      right: 20,
      backgroundColor: 'rgba(255,255,255,0.9)',
      borderRadius: 25,
      padding: 5,
      shadowColor: '#000',
      shadowOffset: { width: 0, height: 2 },
      shadowOpacity: 0.25,
      shadowRadius: 3.84,
      elevation: 5,
  },
  filterButton: {
      flexDirection: 'row',
      alignItems: 'center',
      paddingHorizontal: 15,
      paddingVertical: 8,
      borderRadius: 20,
      gap: 8,
  },
  filterButtonActive: {
      backgroundColor: '#007AFF',
  },
  filterText: {
      fontWeight: '600',
      color: '#007AFF',
  },
  filterTextActive: {
      color: '#fff',
  }
});