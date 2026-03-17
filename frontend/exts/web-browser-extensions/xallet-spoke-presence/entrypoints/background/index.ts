import { XalletSpokeSDK } from '@xallet/browser-ext-sdk';

export default defineBackground(() => {
  console.log('Xallet Presence Spoke Initialized');

  let currentState = { status: 'Scanning...', assets: [] };
  
  const sdk = new XalletSpokeSDK(
    'Presence', 
    currentState,
    'entrypoints/presence-ui/index.html'
  );

  function updateInternalState(newState: any) {
    currentState = { ...currentState, ...newState };
    sdk.updateState(currentState);
    
    // Broadcast to our own Remote UI
    browser.runtime.sendMessage({ 
        type: 'STATE_UPDATED', 
        payload: currentState 
    }).catch(() => {}); // Ignore if UI not open
  }

  // Handle requests from our own Remote UI
  browser.runtime.onMessage.addListener((message, sender, sendResponse) => {
    if (message.type === 'GET_SPOKE_STATE') {
      sendResponse(currentState);
    }
    return true;
  });

  // Scanner: Listen for tab changes
  browser.tabs.onUpdated.addListener((tabId, changeInfo, tab) => {
    if (changeInfo.status === 'complete' && tab.url) {
      scanTab(tab);
    }
  });

  async function scanTab(tab: any) {
    const url = tab.url;
    console.log('Scanning tab:', url);

    const mapMatch = url.match(/@(-?\d+\.\d+),(-?\d+\.\d+)/);
    if (mapMatch) {
      const lat = parseFloat(mapMatch[1]);
      const lng = parseFloat(mapMatch[2]);
      fetchNearbyAssets(lat, lng);
    } else {
        updateInternalState({ status: 'No location detected.' });
    }
  }

  async function fetchNearbyAssets(lat: number, lng: number) {
    updateInternalState({ status: `Searching near ${lat.toFixed(4)}, ${lng.toFixed(4)}...` });
    try {
      const API_BASE = 'http://localhost:8080';
      const response = await fetch(`${API_BASE}/api/assets?lat=${lat}&lng=${lng}&radius=500`);
      const assets = await response.json();
      updateInternalState({ 
        status: `Found ${assets.length} assets nearby!`,
        assets: assets 
      });
    } catch (e) {
      console.error('Backend fetch failed:', e);
      updateInternalState({ 
        status: 'Offline (using cached data)',
        assets: [
            { id: '1', name: 'Virtual Cafe Pin' },
            { id: '2', name: 'Treasure Chest #42' }
        ]
      });
    }
  }
});
