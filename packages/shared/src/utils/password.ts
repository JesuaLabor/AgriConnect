/** The shortest password for a role, as the server enforces it: 8 for members (farmer, buyer, supplier), 12 for everybody else (staff, administrators). */
export const MEMBER_MIN_PASSWORD = 8;
export const STAFF_MIN_PASSWORD = 12;
export const minPasswordLength = (role?: string): number => (role === 'farmer' || role === 'buyer' || role === 'supplier' ? MEMBER_MIN_PASSWORD : STAFF_MIN_PASSWORD);
