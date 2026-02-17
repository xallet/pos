import axios from 'axios';
import { Platform } from 'react-native';

const BASE_URL = Platform.select({
  android: 'http://10.0.2.2:8080',
  ios: 'http://localhost:8080',
  web: 'http://localhost:8080',
  default: 'http://localhost:8080',
});

const COMPASS_URL = Platform.select({
  android: 'http://10.0.2.2:8083',
  ios: 'http://localhost:8083',
  web: 'http://localhost:8083',
  default: 'http://localhost:8083',
});

const RADAR_URL = Platform.select({
  android: 'http://10.0.2.2:8084',
  ios: 'http://localhost:8084',
  web: 'http://localhost:8084',
  default: 'http://localhost:8084',
});

const api = axios.create({
  baseURL: BASE_URL,
});

const compassApi = axios.create({
  baseURL: COMPASS_URL,
});

const radarApi = axios.create({
  baseURL: RADAR_URL,
});

export interface Asset {
  id: string;
  name: string;
  description: string;
  lat: number;
  lng: number;
  // Add other fields as per backend response
}

export interface PinVideo {
  id: string;
  pin_id: string;
  video_url: string;
  created_at: string;
}

export interface Pin {
  id: string;
  lat: number;
  lng: number;
  videos: PinVideo[];
  status: string;
  created_at: string;
  expires_at: string;
  is_private: boolean;
}

export interface DiscoveryData {
  assets: Asset[];
  pins: Pin[];
}

export const fetchAssets = async (lat: number, lng: number): Promise<Asset[]> => {
  try {
    const response = await api.get(`/api/assets`, {
      params: { lat, lng },
    });
    return response.data;
  } catch (error) {
    console.error('Error fetching assets:', error);
    return [];
  }
};

export const fetchDiscovery = async (lat: number, lng: number, showPrivate: boolean = false, radius?: number): Promise<DiscoveryData> => {
  try {
    const response = await api.get(`/api/discovery`, {
      params: { lat, lng, show_private: showPrivate, radius },
    });
    return response.data;
  } catch (error) {
    console.error('Error fetching discovery data:', error);
    return { assets: [], pins: [] };
  }
};

export const scanRadar = async (lat: number, lng: number, radius?: number): Promise<Asset[]> => {
  try {
    const response = await radarApi.get(`/api/radar/scan`, {
      params: { lat, lng, radius },
    });
    return response.data;
  } catch (error) {
    console.error('Error scanning radar:', error);
    return [];
  }
};

export const createPin = async (lat: number, lng: number, isPrivate: boolean = false): Promise<string | null> => {
  try {
    const response = await compassApi.post('/api/pins', { lat, lng, is_private: isPrivate });
    return response.data.id;
  } catch (error) {
    console.error('Error creating pin:', error);
    return null;
  }
};

export const fetchPendingPins = async (): Promise<Pin[]> => {
  try {
    const response = await compassApi.get('/api/pins/pending');
    return response.data;
  } catch (error) {
    console.error('Error fetching pending pins:', error);
    return [];
  }
};

export const uploadPinVideo = async (pinId: string, videoUri: string): Promise<boolean> => {
  try {
    const formData = new FormData();
    const filename = videoUri.split('/').pop() || 'video.mp4';
    const match = /\.(\w+)$/.exec(filename);
    const type = match ? `video/${match[1]}` : `video`;

    formData.append('video', {
      uri: videoUri,
      name: filename,
      type,
    } as any);

    await compassApi.post(`/api/pins/${pinId}/upload`, formData, {
      headers: {
        'Content-Type': 'multipart/form-data',
      },
    });
    return true;
  } catch (error) {
    console.error('Error uploading video:', error);
    return false;
  }
};

export const pinLocation = async (lat: number, lng: number, videoUri: string): Promise<boolean> => {
  // Utility for backward compatibility or immediate flow
  const pinId = await createPin(lat, lng);
  if (!pinId) return false;
  return await uploadPinVideo(pinId, videoUri);
};

export default api;
