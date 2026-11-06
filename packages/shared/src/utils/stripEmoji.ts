/**
 * Notification titles are written by the server and may start with an emoji (for example a building icon before
 * "Program Application Approved!"). The app shows its own icon per notification type, so a leading emoji is dropped
 * for display only; the stored title is unchanged (emails and other clients still see it).
 */
export const stripLeadingEmoji = (text: string): string => text.replace(/^[\s\p{Extended_Pictographic}\uFE0F\u200D]+/u, '');
