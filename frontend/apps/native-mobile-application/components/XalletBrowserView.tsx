import { requireNativeViewManager } from 'expo-modules-core';
import type { ComponentType } from 'react';
import { Platform, StyleSheet, Text, View, type ViewProps } from 'react-native';

export type XalletBrowserState = {
  url: string;
  title: string;
  loading: boolean;
  progress: number;
  canGoBack: boolean;
  canGoForward: boolean;
  error?: string;
};

export type XalletBrowserNavigationCommand = {
  id: number;
  action: 'back' | 'forward' | 'reload' | 'stop';
};

type NativeBrowserViewProps = ViewProps & {
  url?: string;
  navigationCommand?: XalletBrowserNavigationCommand;
  onStateChange?: (event: { nativeEvent: XalletBrowserState }) => void;
};

let NativeBrowserView: ComponentType<NativeBrowserViewProps> | undefined;
if (Platform.OS === 'ios' || Platform.OS === 'android') {
  try {
    NativeBrowserView = requireNativeViewManager<NativeBrowserViewProps>('XalletLinkEngine');
  } catch {
    NativeBrowserView = undefined;
  }
}

export function XalletBrowserView(props: NativeBrowserViewProps) {
  if (!NativeBrowserView) {
    return (
      <View style={[styles.fallback, props.style]}>
        <Text style={styles.fallbackTitle}>Native browser workspace</Text>
        <Text style={styles.fallbackText}>
          Use an iOS or Android development build to open the native browser surface.
        </Text>
      </View>
    );
  }
  return <NativeBrowserView {...props} />;
}

const styles = StyleSheet.create({
  fallback: { alignItems: 'center', backgroundColor: '#0b1520', justifyContent: 'center', padding: 24 },
  fallbackTitle: { color: '#f5f8fc', fontSize: 18, fontWeight: '800' },
  fallbackText: { color: '#8fa2b3', marginTop: 8, textAlign: 'center' },
});
