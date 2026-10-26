import type { CapacitorConfig } from '@capacitor/cli';

const config: CapacitorConfig = {
  appId: 'ph.gov.agriconnect',
  appName: 'AgriConnect',
  webDir: 'dist',
  android: {
    // The API may be plain http on a LAN during development.
    allowMixedContent: true,
  },
  server: {
    androidScheme: 'https',
    cleartext: true,
  },
};

export default config;
