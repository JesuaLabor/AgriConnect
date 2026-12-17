import { useEffect, useMemo, useRef, type ComponentType, type Ref } from 'react';
import { View, Text } from 'react-native';
import { WebView as RNWebView, type WebViewMessageEvent, type WebViewProps } from 'react-native-webview';
import type { Corner } from '@agri/shared/utils/fieldGeometry';
import { buildMapHtml, mapReady, type MapConfig } from '@/map/mapHtml';
import { parseFromMap, setRingScript, type FromMap } from '@/map/bridge';

// react-native-webview 14 types the component as a plain function, which hides `ref`; this says what it really accepts.
interface WebViewHandle { injectJavaScript: (script: string) => void }
const WebView = RNWebView as unknown as ComponentType<WebViewProps & { ref?: Ref<WebViewHandle> }>;

const CONFIG: MapConfig = { token: (process.env.EXPO_PUBLIC_MAPBOX_TOKEN ?? '').trim(), dev: __DEV__ };

/** The satellite map in a WebView. The page only reports taps and drags; the corners live in the screen's state. */
export function FarmMap({ ring, editable, onEvent }: { ring: Corner[]; editable: boolean; onEvent: (e: FromMap) => void }) {
  const ref = useRef<WebViewHandle>(null);
  const ready = useRef(false);
  const html = useMemo(() => buildMapHtml(CONFIG), []);
  const push = () => ref.current?.injectJavaScript(setRingScript(ring, editable));
  useEffect(() => { if (ready.current) push(); }, [ring, editable]); // eslint-disable-line react-hooks/exhaustive-deps
  if (!mapReady(CONFIG)) return <View style={{ height: 320, justifyContent: 'center', padding: 16 }}><Text>The map is not set up in this build.</Text></View>;
  return (
    <View style={{ height: 360, borderRadius: 12, overflow: 'hidden' }}>
      <WebView
        ref={ref}
        originWhitelist={['about:*']}
        source={{ html, baseUrl: 'https://localhost' }}
        javaScriptEnabled
        domStorageEnabled={false}
        allowFileAccess={false}
        setSupportMultipleWindows={false}
        onShouldStartLoadWithRequest={(r: { url: string }) => r.url.startsWith('about:') || r.url.startsWith('https://localhost')}
        onMessage={(ev: WebViewMessageEvent) => {
          const m = parseFromMap(ev.nativeEvent.data);
          if (!m) return;
          if (m.t === 'ready') { ready.current = true; push(); }
          onEvent(m);
        }}
        accessibilityLabel="Farm map. Tap the map to place a corner."
      />
    </View>
  );
}
