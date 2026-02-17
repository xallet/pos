<template>
  <ion-page>
    <ion-header translucent>
      <ion-toolbar>
        <ion-title>Jangolova</ion-title>
      </ion-toolbar>
    </ion-header>
    <ion-content :fullscreen="true" class="ion-padding">
      <ion-card>
        <ion-card-header>
          <ion-card-title>Session Link</ion-card-title>
          <ion-card-subtitle>Shared from WhatsApp/Telegram</ion-card-subtitle>
        </ion-card-header>
        <ion-card-content>
          <p>
            This view uses the location you shared from chat. If you opened this without sending your
            location, go back to WhatsApp/Telegram, share your location, and tap the link we send you.
          </p>
          <ion-text color="medium" v-if="!hasSessionLocation">
            Waiting for location from session...
          </ion-text>
          <ion-text color="success" v-else>
            Location received: {{ sessionLatLng?.lat.toFixed(5) }}, {{ sessionLatLng?.lng.toFixed(5) }}
          </ion-text>
        </ion-card-content>
      </ion-card>

      <ion-card>
        <ion-card-header>
          <ion-card-title>Map & Nearby Assets</ion-card-title>
          <ion-card-subtitle>OpenStreetMap with drops around your session</ion-card-subtitle>
        </ion-card-header>
        <ion-card-content>
          <div id="map" class="map"></div>
          <ion-list class="ion-margin-top" v-if="assets.length">
            <ion-item v-for="asset in assets" :key="asset.id">
              <ion-label>
                <h2>{{ asset.name }}</h2>
                <p>{{ asset.description }}</p>
              </ion-label>
            </ion-item>
          </ion-list>
          <ion-note v-else>No assets loaded yet.</ion-note>
          <ion-text color="danger" v-if="assetError" class="ion-margin-top">
            {{ assetError }}
          </ion-text>
        </ion-card-content>
      </ion-card>
    </ion-content>
  </ion-page>
</template>

<script setup lang="ts">
import {
  IonButton,
  IonCard,
  IonCardContent,
  IonCardHeader,
  IonCardSubtitle,
  IonCardTitle,
  IonContent,
  IonHeader,
  IonItem,
  IonLabel,
  IonList,
  IonNote,
  IonPage,
  IonText,
  IonTitle,
  IonToolbar,
} from "@ionic/vue";
import { onMounted, ref } from "vue";

type Asset = {
  id: string;
  name: string;
  description: string;
  coordinates?: { lat: number; lng: number }[];
};

const assets = ref<Asset[]>([]);
const assetError = ref("");

const sessionLatLng = ref<{ lat: number; lng: number } | null>(null);
const hasSessionLocation = ref(false);
const leafletRef = ref<any>(null);
const mapRef = ref<any>(null);
const markersRef = ref<any>(null);

function readSessionFromURL() {
  const params = new URLSearchParams(window.location.search);
  const lat = params.get("lat");
  const lng = params.get("lng");
  if (!lat || !lng) return;
  const parsedLat = Number.parseFloat(lat);
  const parsedLng = Number.parseFloat(lng);
  if (Number.isFinite(parsedLat) && Number.isFinite(parsedLng)) {
    sessionLatLng.value = { lat: parsedLat, lng: parsedLng };
    hasSessionLocation.value = true;
  }
}

async function ensureLeaflet() {
  if (leafletRef.value) return leafletRef.value;
  const css = document.createElement("link");
  css.rel = "stylesheet";
  css.href = "https://unpkg.com/leaflet@1.9.4/dist/leaflet.css";
  document.head.appendChild(css);
  leafletRef.value = await import("https://unpkg.com/leaflet@1.9.4/dist/leaflet-src.esm.js");
  return leafletRef.value;
}

async function loadAssets() {
  if (!sessionLatLng.value) return;
  assetError.value = "";
  const params = new URLSearchParams({
    lat: sessionLatLng.value.lat.toString(),
    lng: sessionLatLng.value.lng.toString(),
  });
  try {
    const res = await fetch(`/api/assets?${params.toString()}`);
    if (!res.ok) {
      throw new Error("Failed to load assets");
    }
    assets.value = await res.json();
  } catch (err) {
    assetError.value = "Could not load assets. Please refresh the link.";
    console.error(err);
  }
}

async function initMap() {
  if (!sessionLatLng.value) return;
  const L = await ensureLeaflet();
  const mapContainer = document.getElementById("map");
  if (!mapContainer) return;

  if (!mapRef.value) {
    mapRef.value = L.map(mapContainer).setView([sessionLatLng.value.lat, sessionLatLng.value.lng], 15);
    L.tileLayer("https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png", {
      maxZoom: 19,
      attribution: "© OpenStreetMap contributors",
    }).addTo(mapRef.value);
    markersRef.value = L.layerGroup().addTo(mapRef.value);
  } else {
    mapRef.value.setView([sessionLatLng.value.lat, sessionLatLng.value.lng], 15);
    markersRef.value?.clearLayers();
  }

  if (markersRef.value) {
    L.marker([sessionLatLng.value.lat, sessionLatLng.value.lng], { title: "You" }).addTo(markersRef.value);
    assets.value.forEach((asset) => {
      const coord = asset.coordinates?.[0];
      if (!coord) return;
      L.marker([coord.lat, coord.lng], { title: asset.name }).addTo(markersRef.value).bindPopup(asset.name);
    });
  }
}

onMounted(async () => {
  readSessionFromURL();
  await loadAssets();
  await initMap();
});
</script>

<style scoped>
.map {
  width: 100%;
  height: 320px;
  border-radius: 12px;
  overflow: hidden;
}
</style>
