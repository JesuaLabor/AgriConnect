import React, { createContext, useContext } from 'react';
import { useColorScheme } from 'react-native';
import { tokens, type Tokens } from '@agri/shared/theme/tokens.generated';

interface ThemeValue { dark: boolean; t: Tokens }
const ThemeContext = createContext<ThemeValue>({ dark: false, t: tokens.light });

/** The web app's design tokens (generated from its CSS), light or dark by the phone's setting. */
export const ThemeProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const dark = useColorScheme() === 'dark';
  return <ThemeContext.Provider value={{ dark, t: dark ? tokens.dark : tokens.light }}>{children}</ThemeContext.Provider>;
};

export const useTheme = (): ThemeValue => useContext(ThemeContext);
