import type { CapacitorConfig } from '@capacitor/cli';

// Plain http, mixed content and WebView debugging exist only for a development build on a LAN
// (CAP_DEV=1 npm run android:apk, which build-apk.sh sets when VITE_API_URL starts with http://).
// A release build never has them.
const dev = process.env.CAP_DEV === '1';

const config: CapacitorConfig = {
  appId: 'ph.gov.agriconnect',
  appName: 'AgriConnect',
  webDir: 'dist',
  loggingBehavior: dev ? 'debug' : 'none',
  android: {
    allowMixedContent: dev,
    webContentsDebuggingEnabled: dev,
  },
  server: {
    androidScheme: 'https',
    cleartext: dev,
  },
};

export default config;
