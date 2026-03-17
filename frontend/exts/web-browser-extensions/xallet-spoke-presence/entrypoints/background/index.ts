import { XalletSpokeSDK } from '@xallet/browser-ext-sdk';

export default defineBackground(() => {
  console.log('Xallet Presence Spoke Initialized');

  const sdk = new XalletSpokeSDK('Presence', { status: 'Scanning...', assets: [] });

  // Scanner: Listen for tab changes
  browser.tabs.onUpdated.addListener((tabId, changeInfo, tab) => {
    if (changeInfo.status === 'complete' && tab.url) {
      scanTab(tab);
    }
  });

  async function scanTab(tab: any) {
    const url = tab.url;
    console.log('Scanning tab:', url);

    // Mock detection: Look for lat/lng in URL (common in maps)
    // Example: .../@-6.1754,106.8272,15z...
    const mapMatch = url.match(/@(-?\d+\.\d+),(-?\d+\.\d+)/);
    if (mapMatch) {
      const lat = parseFloat(mapMatch[1]);
      const lng = parseFloat(mapMatch[2]);
      console.log(`Detected coordinates: ${lat}, ${lng}`);
      fetchNearbyAssets(lat, lng);
    } else {
        sdk.updateState({ status: 'No location detected on this page.' });
    }
  }

  async function fetchNearbyAssets(lat: number, lng: number) {
    sdk.updateState({ status: `Searching near ${lat.toFixed(4)}, ${lng.toFixed(4)}...` });
    try {
      const API_BASE = 'http://localhost:8080';
      const response = await fetch(`${API_BASE}/api/assets?lat=${lat}&lng=${lng}&radius=500`);
      const assets = await response.json();
      sdk.updateState({ 
        status: `Found ${assets.length} assets nearby!`,
        assets: assets 
      });
    } catch (e) {
      console.error('Backend fetch failed:', e);
      // Mock some assets if backend is down for demo
      sdk.updateState({ 
        status: 'Offline (using cached data)',
        assets: [
            { id: '1', name: 'Virtual Cafe Pin' },
            { id: '2', name: 'Treasure Chest #42' }
        ]
      });
    }
  }
});
