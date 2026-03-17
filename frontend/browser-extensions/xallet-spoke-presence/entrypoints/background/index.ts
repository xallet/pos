export default defineBackground(() => {
  console.log('Xallet Presence Spoke Initialized');

  let hubId: string | null = null;

  async function discoverHub() {
    // In dev, we can iterate through installed extensions to find the one with 'Xallet Hub' name
    // or use a broadcasting mechanism. For now, we'll try to find it by name.
    const extensions = await browser.management.getAll();
    const hub = extensions.find(ext => ext.name === 'Xallet Hub' && ext.enabled);
    if (hub) {
      hubId = hub.id;
      console.log('Discovered Xallet Hub:', hubId);
      registerWithHub();
    }
  }

  async function registerWithHub() {
    if (!hubId) return;
    try {
      const response = await browser.runtime.sendMessage(hubId, {
        type: 'REGISTER_SPOKE',
        payload: { 
            name: 'Presence',
            initialState: { status: 'Scanning...', assets: [] }
        }
      });
      console.log('Registered with Hub:', response);
    } catch (e) {
      console.error('Registration failed:', e);
    }
  }

  async function updateHubState(state: any) {
    if (!hubId) return;
    try {
      await browser.runtime.sendMessage(hubId, {
        type: 'UPDATE_SPOKE_STATE',
        payload: state
      });
    } catch (e) {
       console.error('Failed to update hub state:', e);
    }
  }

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
        // Fallback or generic scan
        updateHubState({ status: 'No location detected on this page.' });
    }
  }

  async function fetchNearbyAssets(lat: number, lng: number) {
    updateHubState({ status: `Searching near ${lat.toFixed(4)}, ${lng.toFixed(4)}...` });
    try {
      const API_BASE = 'http://localhost:8080';
      const response = await fetch(`${API_BASE}/api/assets?lat=${lat}&lng=${lng}&radius=500`);
      const assets = await response.json();
      updateHubState({ 
        status: `Found ${assets.length} assets nearby!`,
        assets: assets 
      });
    } catch (e) {
      console.error('Backend fetch failed:', e);
      // Mock some assets if backend is down for demo
      updateHubState({ 
        status: 'Offline (using cached data)',
        assets: [
            { id: '1', name: 'Virtual Cafe Pin' },
            { id: '2', name: 'Treasure Chest #42' }
        ]
      });
    }
  }

  discoverHub();
  // Re-discover if hub might have been reloaded
  setInterval(discoverHub, 10000);
});
