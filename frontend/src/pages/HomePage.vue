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
          <ion-card-title>Nearby Drops</ion-card-title>
          <ion-card-subtitle>Share your location to view assets</ion-card-subtitle>
        </ion-card-header>
        <ion-card-content>
          <p class="ion-margin-bottom">
            Connect through WhatsApp or Telegram to collect assets around you.
          </p>
          <ion-button expand="block" color="primary" @click="requestLocation">
            Share location
          </ion-button>
          <ion-list class="ion-margin-top" v-if="assets.length">
            <ion-item v-for="asset in assets" :key="asset.id">
              <ion-label>
                <h2>{{ asset.name }}</h2>
                <p>{{ asset.description }}</p>
              </ion-label>
            </ion-item>
          </ion-list>
          <ion-note v-else>No assets loaded yet.</ion-note>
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
  IonTitle,
  IonToolbar,
} from "@ionic/vue";
import { ref } from "vue";

type Asset = {
  id: string;
  name: string;
  description: string;
};

const assets = ref<Asset[]>([]);

async function requestLocation() {
  if (!navigator.geolocation) {
    console.warn("Geolocation not supported.");
    return;
  }

  navigator.geolocation.getCurrentPosition(async (position) => {
    const params = new URLSearchParams({
      lat: position.coords.latitude.toString(),
      lng: position.coords.longitude.toString(),
    });

    try {
      const res = await fetch(`/api/assets?${params.toString()}`);
      if (!res.ok) {
        throw new Error("Failed to load assets");
      }
      assets.value = await res.json();
    } catch (err) {
      console.error(err);
    }
  });
}
</script>
