import React from 'react';
import { MapContainer, TileLayer, Marker, Popup, useMap, Circle, useMapEvents } from 'react-leaflet';
import { StyleSheet, View } from 'react-native';
import L from 'leaflet';
import { Asset, Pin } from '../services/api';

// Fix for default marker icon in Webpack/Metro environments
const iconUrl = 'https://unpkg.com/leaflet@1.9.4/dist/images/marker-icon.png';
const iconRetinaUrl = 'https://unpkg.com/leaflet@1.9.4/dist/images/marker-icon-2x.png';
const shadowUrl = 'https://unpkg.com/leaflet@1.9.4/dist/images/marker-shadow.png';

const DefaultIcon = L.icon({
    iconUrl,
    iconRetinaUrl,
    shadowUrl,
    iconSize: [25, 41],
    iconAnchor: [12, 41],
    popupAnchor: [1, -34],
    shadowSize: [41, 41]
});

// Custom icon for pins (social proof)
const PinIcon = L.icon({
    iconUrl: 'https://raw.githubusercontent.com/pointhi/leaflet-color-markers/master/img/marker-icon-green.png',
    shadowUrl: shadowUrl,
    iconSize: [25, 41],
    iconAnchor: [12, 41],
    popupAnchor: [1, -34],
    shadowSize: [41, 41]
});

L.Marker.prototype.options.icon = DefaultIcon;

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

// Component to handle observation point updates
function MapEvents({ onRegionChange }: { onRegionChange?: (region: { latitude: number, longitude: number }) => void }) {
  const map = useMapEvents({
    dragend: () => {
      const center = map.getCenter();
      if (onRegionChange) onRegionChange({ latitude: center.lat, longitude: center.lng });
    },
    zoomend: () => {
      const center = map.getCenter();
      if (onRegionChange) onRegionChange({ latitude: center.lat, longitude: center.lng });
    }
  });
  return null;
}

// Component to recenter map when props change (e.g. initial load or URL change)
function MapUpdater({ center }: { center: [number, number] }) {
  const map = useMap();
  React.useEffect(() => {
    map.setView(center);
  }, [center]);
  return null;
}

export default function Map({ latitude, longitude, assets, pins, userLatitude, userLongitude, onRegionChange, onPinPress, onAssetPress }: MapProps) {
  return (
    <View style={styles.container}>
      <MapContainer 
        center={[latitude, longitude]} 
        zoom={13} 
        style={{ width: '100%', height: '100%' }}
      >
        <TileLayer
          attribution='&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors'
          url="https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png"
        />
        <MapEvents onRegionChange={onRegionChange} />
        <MapUpdater center={[latitude, longitude]} />

        {userLatitude && userLongitude && (
            <Circle 
                center={[userLatitude, userLongitude]} 
                radius={200} 
                pathOptions={{ color: 'blue', fillColor: 'blue', opacity: 0.2, fillOpacity: 0.1 }} 
            />
        )}

        {assets.map((asset) => (
            <Marker 
              key={asset.id} 
              position={[asset.lat, asset.lng]}
              eventHandlers={{
                click: () => {
                  if (onAssetPress) onAssetPress(asset);
                }
              }}
            >
                <Popup>
                    <strong>{asset.name}</strong><br/>
                    {asset.description}
                </Popup>
            </Marker>
        ))}

        {pins.map((pin) => (
            <Marker 
              key={pin.id} 
              position={[pin.lat, pin.lng]} 
              icon={PinIcon}
              eventHandlers={{
                click: () => {
                  if (onPinPress && pin.status === 'completed') onPinPress(pin);
                }
              }}
            >
                <Popup>
                    <strong>Recent Activity</strong><br/>
                    {pin.status === 'completed' ? "Proof shared. Click to watch!" : "Awaiting proof..."}
                </Popup>
            </Marker>
        ))}
      </MapContainer>
    </View>
  );
}

const styles = StyleSheet.create({
  container: {
    flex: 1,
    width: '100%',
    height: '100%',
  },
});
