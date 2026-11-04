/** Only farmers and buyers shop (mirrors the server's canBuy); staff, admins and suppliers browse only. */
export const isPurchaser = (role?: string): boolean => role === 'farmer' || role === 'buyer';
