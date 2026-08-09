import axios from 'axios';
import { Platform } from 'react-native';

const BASE_URL = Platform.select({
  android: 'http://10.0.2.2:8080',
  ios: 'http://localhost:8080',
  web: 'http://localhost:8080',
  default: 'http://localhost:8080',
});

const api = axios.create({
  baseURL: BASE_URL,
});

export interface Asset {
  id: string;
  name: string;
  description: string;
  lat: number;
  lng: number;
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

export default api;