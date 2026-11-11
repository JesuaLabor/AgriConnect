import { useEffect } from 'react';

/** Gives a page outside the signed-in layout its own browser-tab title (WCAG 2.4.2); the layout's breadcrumb does it for the rest. */
export function usePageTitle(title: string): void {
  useEffect(() => {
    document.title = `${title} · AgriConnect`;
  }, [title]);
}
