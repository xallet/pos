import React from 'react';
import MapView, { Marker, PROVIDER_DEFAULT, PROVIDER_GOOGLE, Circle } from 'react-native-maps';
import { StyleSheet, View, Platform } from 'react-native';
import { Asset, Pin } from '../services/api';

interface MapProps {
  latitude: number;
  longitude: number;
  assets: Asset[];
  pins: Pin[];
  userLatitude?: number;
  userLongitude?: number;
  onRegionChange?: (region: { latitude: number; longitude: number }) => void;
  onPinPress?: (pin: Pin) => void;
  onAssetPress?: (asset: Asset) => void;
}

export default function Map({ latitude, longitude, assets, pins, userLatitude, userLongitude, onRegionChange, onPinPress, onAssetPress }: MapProps) {
  return (
    <View style={styles.container}>
      <MapView
        provider={Platform.OS === 'android' ? PROVIDER_GOOGLE : PROVIDER_DEFAULT}
        style={styles.map}
        initialRegion={{
          latitude: latitude,
          longitude: longitude,
          latitudeDelta: 0.05,
          longitudeDelta: 0.05,
        }}
        onRegionChangeComplete={(region) => {
            if (onRegionChange) onRegionChange(region);
        }}
        showsUserLocation={true}
      >
        {userLatitude && userLongitude && (
            <Circle 
                center={{ latitude: userLatitude, longitude: userLongitude }}
                radius={100}
                fillColor="rgba(0, 122, 255, 0.1)"
                strokeColor="rgba(0, 122, 255, 0.3)"
            />
        )}

        {assets.map((asset) => (
            <Marker
                key={asset.id}
                coordinate={{ latitude: asset.lat, longitude: asset.lng }}
                title={asset.name}
                description={asset.description}
                onPress={() => {
                    if (onAssetPress) onAssetPress(asset);
                }}
            />
        ))}

        {pins.map((pin) => (
            <Marker
                key={pin.id}
                coordinate={{ latitude: pin.lat, longitude: pin.lng }}
                title="Recent Pin"
                description={pin.status === 'completed' ? "Tap to view proof" : "Awaiting proof..."}
                pinColor="green"
                onPress={() => {
                    if (onPinPress && pin.status === 'completed') onPinPress(pin);
                }}
            />
        ))}
      </MapView>
    </View>
  );
}

const styles = StyleSheet.create({
  container: {
    flex: 1,
  },
  map: {
    width: '100%',
    height: '100%',
  },
});
