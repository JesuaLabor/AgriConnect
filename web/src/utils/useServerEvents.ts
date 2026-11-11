import { useEffect, useRef } from 'react';
import { onServerEvent, type ServerEvent } from './serverEvents';

/** Calls `fn` for every server event while the component is mounted (the latest `fn` is always used). */
export function useServerEvents(fn: (e: ServerEvent) => void): void {
  const latest = useRef(fn);
  latest.current = fn;
  useEffect(() => onServerEvent((e) => latest.current(e)), []);
}

/**
 * Events that mean "a chat count changed" (badges, the conversation list). Includes "read", which the server sends when you read
 * something in another tab, so never use it to refetch messages: fetching messages marks them read, which sends "read" again.
 */
export const isChatEvent = (e: ServerEvent): boolean => e.type === 'resync' || e.type === 'read' || (e.type === 'notification' && e.kind === 'chat_message');

/** Events that mean "a message arrived" (or a gap): refetch the open conversation. */
export const isChatArrival = (e: ServerEvent): boolean => e.type === 'resync' || (e.type === 'notification' && e.kind === 'chat_message');

/** Events that mean "an order or a payment changed". */
export const isOrderEvent = (e: ServerEvent): boolean =>
  e.type === 'resync' || (e.type === 'notification' && (e.kind === 'order_status' || e.kind === 'payment_status'));
