// Metro (the bundler) must also read the shared package that sits next to this app (design tokens, types, pure helpers used by the web app too).
const { getDefaultConfig } = require('expo/metro-config');
const path = require('node:path');

const config = getDefaultConfig(__dirname);
const shared = path.resolve(__dirname, '../packages/shared/src');
config.watchFolders = [...(config.watchFolders ?? []), shared];
config.resolver.extraNodeModules = { ...(config.resolver.extraNodeModules ?? {}), '@agri/shared': shared };

module.exports = config;
