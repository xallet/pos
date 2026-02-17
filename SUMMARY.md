# Project Summary: Roadmap

## Overview
Roadmap is a location-based "Proof of Presence" platform.
**Maintained by:** AI Agent
**Companion Document:** `PRODUCT.md`

---

## Technical Architecture

### Frontend (React Native / Expo)
*   **Framework:** React Native (Expo SDK 52) + TypeScript.
*   **Navigation:** Expo Router.
*   **Architecture:** New Architecture (Turbo Modules).

### Feature Modules
1.  **Portal (Discovery):**
    *   **Tech:** `react-native-maps` (Mobile), `react-leaflet` (Web), `expo-video`.
    *   **Status:** ✅ MVP Social Discovery & Playback.
    *   **Features:** Radius-based asset interaction (250m), Multi-video swiping, Like/Save actions.
2.  **Compass (Verification):**
    *   **Tech:** `expo-location` (GPS), `expo-camera`, `expo-image-picker`, Minio/S3.
    *   **Status:** ✅ MVP Compass Implemented.
    *   **Features:** 24h upload window, Privacy toggle (Public/Private), Multi-video uploads per pin.

3.  **Radar (Collection/Discovery):**
    *   **Tech:** `expo-av` (Microphone/Audio), Proximity discovery.
    *   **Status:** ✅ MVP Radar Implemented (5s audio capture + Location scan).
    *   **Features:** Shazam-style pulse animation, simultaneous audio + location discovery.

### Backend (Go + Node)
*   **Services:** `portal`, `relay`, `compass`, `radar`, `admin` (AdminJS), `whatsapp-bot`, `telegram-bot`.
*   **API:** Supports Asset fetching (`GET /api/assets`) and Auth.

---

## Current Status (MVP Phase 1)
*   ✅ **Project Renaming:** Renamed from Jangolova to Roadmap (Docker, Go imports, Docs).
*   ✅ **Frontend Foundation:** React Native app running on Web/Android/iOS.
*   ✅ **Portal (Map View):** Users can see location and assets.
*   ✅ **Compass (Pinning):** MVP Pinning and Video recording logic implemented.
*   🚧 **Auth & Backend Integration:** Connecting the Compass video upload to the Go backend.

---

## Key Decisions
*   **Three-Pillar UX:** Separation of concerns into Portal (Map), Compass (Pin/Video), and Radar (Scan) to simplify the user interface.