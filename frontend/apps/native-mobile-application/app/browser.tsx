import { useLocalSearchParams } from 'expo-router';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ActivityIndicator,
  AppState,
  BackHandler,
  KeyboardAvoidingView,
  Platform,
  Pressable,
  SafeAreaView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';

import {
  XalletBrowserView,
  type XalletBrowserNavigationCommand,
  type XalletBrowserState,
} from '@/components/XalletBrowserView';
import {
  getDefaultBrowserStatus,
  requestDefaultBrowserRole,
  resolveBrowserInput,
  saveBrowserBookmark,
  type DefaultBrowserStatus,
} from '@/services/browser-workspace';

const HOME = 'https://duckduckgo.com/';

const INITIAL_STATE: XalletBrowserState = {
  url: '',
  title: '',
  loading: false,
  progress: 0,
  canGoBack: false,
  canGoForward: false,
};

export default function BrowserScreen() {
  const params = useLocalSearchParams<{ url?: string }>();
  const incomingURL = useMemo(
    () => typeof params.url === 'string' ? resolveBrowserInput(params.url) : undefined,
    [params.url],
  );
  const [requestedURL, setRequestedURL] = useState(incomingURL ?? HOME);
  const [address, setAddress] = useState(incomingURL ?? HOME);
  const [browser, setBrowser] = useState(INITIAL_STATE);
  const [command, setCommand] = useState<XalletBrowserNavigationCommand>();
  const commandID = useRef(0);
  const [message, setMessage] = useState<string>();
  const [defaultBrowser, setDefaultBrowser] = useState<DefaultBrowserStatus | null>(
    Platform.OS === 'android' ? getDefaultBrowserStatus() : null,
  );
  const sendCommand = useCallback((action: XalletBrowserNavigationCommand['action']) => {
    commandID.current += 1;
    setCommand({ id: commandID.current, action });
  }, []);

  useEffect(() => {
    if (!incomingURL) return;
    setRequestedURL(incomingURL);
    setAddress(incomingURL);
  }, [incomingURL]);

  useEffect(() => {
    if (Platform.OS !== 'android') return;
    const subscription = AppState.addEventListener('change', (state) => {
      if (state === 'active') setDefaultBrowser(getDefaultBrowserStatus());
    });
    return () => subscription.remove();
  }, []);

  useEffect(() => {
    if (Platform.OS !== 'android') return;
    const subscription = BackHandler.addEventListener('hardwareBackPress', () => {
      if (!browser.canGoBack) return false;
      sendCommand('back');
      return true;
    });
    return () => subscription.remove();
  }, [browser.canGoBack, sendCommand]);

  function navigate() {
    const target = resolveBrowserInput(address);
    setAddress(target);
    if (target === requestedURL) {
      sendCommand('reload');
    } else {
      setRequestedURL(target);
    }
    setMessage(undefined);
  }

  async function bookmark() {
    if (!browser.url) return;
    try {
      await saveBrowserBookmark(browser.url, browser.title);
      setMessage('Saved to Browser Passport');
    } catch (cause) {
      setMessage(cause instanceof Error ? cause.message : String(cause));
    }
  }

  async function makeDefaultBrowser() {
    try {
      const result = await requestDefaultBrowserRole();
      if (result.state === 'already-default') {
        setDefaultBrowser(getDefaultBrowserStatus());
        setMessage('Xallet is already your default browser');
      } else {
        setMessage('Choose Xallet in the Android browser-role prompt');
      }
    } catch (cause) {
      setMessage(cause instanceof Error ? cause.message : String(cause));
    }
  }

  return (
    <SafeAreaView style={styles.safe}>
      <KeyboardAvoidingView
        behavior={Platform.OS === 'ios' ? 'padding' : undefined}
        keyboardVerticalOffset={88}
        style={styles.container}>
        <View style={styles.addressRow}>
          <TextInput
            accessibilityLabel="Web address or search"
            autoCapitalize="none"
            autoCorrect={false}
            clearButtonMode="while-editing"
            keyboardType="web-search"
            onChangeText={setAddress}
            onSubmitEditing={navigate}
            placeholder="Search or enter website"
            placeholderTextColor="#6f8293"
            returnKeyType="go"
            selectTextOnFocus
            style={styles.address}
            value={address}
          />
          <Pressable accessibilityRole="button" onPress={navigate} style={styles.goButton}>
            <Text style={styles.goText}>Go</Text>
          </Pressable>
        </View>

        <View style={styles.pageMeta}>
          <Text numberOfLines={1} style={styles.pageTitle}>
            {browser.title || 'Xallet Browser'}
          </Text>
          {browser.loading ? <ActivityIndicator color="#70e1b2" size="small" /> : null}
        </View>
        {browser.loading ? (
          <View style={styles.progressTrack}>
            <View style={[styles.progress, { width: `${Math.max(4, browser.progress * 100)}%` }]} />
          </View>
        ) : null}

        {Platform.OS === 'android' && defaultBrowser?.available && !defaultBrowser.isDefault ? (
          <View style={styles.defaultBrowserRow}>
            <Text style={styles.defaultBrowserText}>Open web links directly in Xallet.</Text>
            <Pressable onPress={() => void makeDefaultBrowser()} style={styles.defaultBrowserButton}>
              <Text style={styles.defaultBrowserButtonText}>Make default</Text>
            </Pressable>
          </View>
        ) : null}

        <XalletBrowserView
          navigationCommand={command}
          onStateChange={({ nativeEvent }) => {
            setBrowser(nativeEvent);
            if (nativeEvent.url) setAddress(nativeEvent.url);
          }}
          style={styles.webView}
          url={requestedURL}
        />

        {browser.error ? <Text style={styles.error}>{browser.error}</Text> : null}
        {message ? <Text style={styles.message}>{message}</Text> : null}

        <View style={styles.toolbar}>
          <ToolButton
            disabled={!browser.canGoBack}
            label="‹"
            accessibilityLabel="Back"
            onPress={() => sendCommand('back')}
          />
          <ToolButton
            disabled={!browser.canGoForward}
            label="›"
            accessibilityLabel="Forward"
            onPress={() => sendCommand('forward')}
          />
          <ToolButton
            label={browser.loading ? '×' : '↻'}
            accessibilityLabel={browser.loading ? 'Stop loading' : 'Reload'}
            onPress={() => sendCommand(browser.loading ? 'stop' : 'reload')}
          />
          <ToolButton
            disabled={!browser.url}
            label="＋"
            accessibilityLabel="Save bookmark to Browser Passport"
            onPress={() => void bookmark()}
          />
        </View>
      </KeyboardAvoidingView>
    </SafeAreaView>
  );
}

function ToolButton({
  accessibilityLabel,
  disabled,
  label,
  onPress,
}: {
  accessibilityLabel: string;
  disabled?: boolean;
  label: string;
  onPress: () => void;
}) {
  return (
    <Pressable
      accessibilityLabel={accessibilityLabel}
      accessibilityRole="button"
      disabled={disabled}
      onPress={onPress}
      style={[styles.toolButton, disabled && styles.disabled]}>
      <Text style={styles.toolText}>{label}</Text>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  safe: { backgroundColor: '#07111a', flex: 1 },
  container: { flex: 1 },
  addressRow: { flexDirection: 'row', gap: 8, paddingHorizontal: 12, paddingTop: 10 },
  address: {
    backgroundColor: '#111f2c', borderColor: '#2d465a', borderRadius: 12, borderWidth: 1,
    color: '#f3f7fb', flex: 1, fontSize: 14, minHeight: 44, paddingHorizontal: 13,
  },
  goButton: {
    alignItems: 'center', backgroundColor: '#70e1b2', borderRadius: 12, justifyContent: 'center',
    minWidth: 48,
  },
  goText: { color: '#06130e', fontWeight: '800' },
  pageMeta: {
    alignItems: 'center', flexDirection: 'row', gap: 8, minHeight: 34, paddingHorizontal: 14,
  },
  pageTitle: { color: '#91a5b6', flex: 1, fontSize: 12 },
  progressTrack: { backgroundColor: '#102536', height: 2 },
  progress: { backgroundColor: '#70e1b2', height: 2 },
  defaultBrowserRow: {
    alignItems: 'center', backgroundColor: '#10241f', flexDirection: 'row', gap: 10,
    justifyContent: 'space-between', paddingHorizontal: 14, paddingVertical: 8,
  },
  defaultBrowserText: { color: '#a8c8bc', flex: 1, fontSize: 12 },
  defaultBrowserButton: {
    backgroundColor: '#70e1b2', borderRadius: 9, paddingHorizontal: 12, paddingVertical: 8,
  },
  defaultBrowserButtonText: { color: '#06130e', fontSize: 12, fontWeight: '800' },
  webView: { backgroundColor: '#fff', flex: 1 },
  toolbar: {
    alignItems: 'center', backgroundColor: '#0b1722', borderTopColor: '#203648', borderTopWidth: 1,
    flexDirection: 'row', justifyContent: 'space-around', minHeight: 54,
  },
  toolButton: { alignItems: 'center', justifyContent: 'center', minHeight: 44, minWidth: 54 },
  toolText: { color: '#70e1b2', fontSize: 28, fontWeight: '500' },
  disabled: { opacity: 0.28 },
  error: { backgroundColor: '#3a1820', color: '#ffb1ba', fontSize: 12, padding: 8 },
  message: { backgroundColor: '#133329', color: '#8ce8c2', fontSize: 12, padding: 8 },
});
