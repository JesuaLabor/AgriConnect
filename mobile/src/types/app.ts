export interface ProduceListing {
  id: string;
  farmerId: string;
  farmerName: string;
  cropName: string;
  category: string;
  quantity: number;
  unit: string;
  pricePerUnit: number;
  location: string;
  description?: string;
  photos?: string[];
  status: string;
  createdAt: string;
}

export type ReactionType = 'like' | 'celebrate' | 'support' | 'love' | 'insight' | 'funny';

export interface Post {
  id: string;
  authorId: string;
  authorName: string;
  authorRole: string;
  authorPhotoUrl?: string;
  /** Job title of a municipality's staff author, as of when they posted. */
  authorPosition?: string;
  isExpert?: boolean;
  category: string;
  title: string;
  body: string;
  imageUrl?: string;
  videoUrl?: string;
  upvotes: number;
  totalReactions?: number;
  reactionCounts?: Partial<Record<ReactionType, number>>;
  myReaction?: ReactionType;
  commentsCount: number;
  isUpvotedByMe?: boolean;
  createdAt: string;
  sharedPost?: Post;
}

export interface PostComment {
  id: string;
  postId: string;
  authorId: string;
  authorName: string;
  authorRole: string;
  authorPhotoUrl?: string;
  authorPosition?: string;
  body: string;
  createdAt: string;
}

/** What the owner edits on their community profile (sent to the owner only). */
export interface ProfileSettings {
  headline: string;
  bio: string;
  crops: string[];
  showBarangay: boolean;
  visibility: 'members' | 'municipality';
  coverUrl: string;
  openTo: string[];
}

export interface PersonResult {
  id: string;
  name: string;
  role: string;
  photoUrl?: string;
  municipality?: string;
  headline?: string;
}

export interface BlockedPerson {
  id: string;
  name: string;
  photoUrl?: string;
}

export type CommunityPost = Post;

/** What anyone signed in may see of a member (the server never sends contact or payment details here). */
export interface MemberProfile {
  id: string;
  name: string;
  role: string;
  position?: string;
  photoUrl?: string;
  isVerified: boolean;
  headline?: string;
  bio?: string;
  crops?: string[];
  province?: string;
  municipality?: string;
  barangay?: string;
  memberSince: string;
  postCount: number;
  isMe: boolean;
  coverUrl?: string;
  openTo?: string[];
  followers: number;
  following: number;
  isFollowing?: boolean;
  /** You blocked this person. */
  isBlocked?: boolean;
  /** Which "open to" chips your role may switch on (yours only). */
  openToChoices?: string[];
  settings?: ProfileSettings;
}

export interface SupplyProduct {
  id: string;
  supplierId: string;
  supplierName: string;
  name: string;
  category: string;
  price: number;
  unit: string;
  stockQuantity: number;
  description?: string;
  images?: string[];
  imageUrl?: string;
  paused?: boolean;
  createdAt: string;
}

/**
 * Payment method chosen at checkout.
 * - cod: Cash on Delivery (default, delivery only)
 * - gcash / maya / bank_transfer / card: online (future PayMongo/Dragonpay)
 */
export type PaymentMethod = 'cod' | 'gcash' | 'maya' | 'bank_transfer' | 'card';

/**
 * Payment lifecycle status.
 * - pending_payment: default for all new orders
 * - paid: confirmed (COD by supplier, online by gateway webhook)
 * - failed: online payment declined
 * - refunded: payment reversed
 */
export type PaymentStatus = 'pending_payment' | 'paid' | 'failed' | 'refunded';

export type SupplyOrderStatus = 'pending' | 'processing' | 'shipped_ready' | 'completed' | 'cancelled';

export interface SupplyOrderItem {
  productId: string;
  productName: string;
  quantity: number;
  pricePerItem: number;
}

export interface SupplyOrder {
  id: string;
  buyerId: string;
  buyerName: string;
  supplierId: string;
  supplierName: string;
  items: SupplyOrderItem[];
  totalAmount: number;
  deliveryMethod: 'delivery' | 'pickup';
  deliveryAddress?: string;
  status: SupplyOrderStatus;
  paymentMethod: PaymentMethod;
  paymentStatus: PaymentStatus;
  paymentNote?: string;
  createdAt: string;
  updatedAt: string;
}

export interface CreateSupplyOrderPayload {
  items: { productId: string; quantity: number }[];
  deliveryMethod: 'delivery' | 'pickup';
  deliveryAddress?: string;
  paymentMethod: PaymentMethod;
}

export interface UpdatePaymentStatusPayload {
  paymentStatus: PaymentStatus;
  paymentNote?: string;
}

/** A price record as the API returns it (one crop, one market, one day). */
export interface MarketPriceRecord {
  id: string;
  cropId?: string;
  cropName: string;
  category: string;
  unit: string;
  price: number;
  region: string;
  marketLocation: string;
  recordedAt: string;
  edited?: boolean;
  originalPrice?: number;
  originalUnit?: string;
  editCount?: number;
}

/** A crop of the platform catalog. */
export interface CatalogCrop {
  id: string;
  name: string;
  localNames: string[];
  defaultUnit: string;
  units: string[];
  emoji?: string;
}

export type WatchDirection = 'any' | 'up' | 'down';

export interface PriceWatch {
  id: string;
  cropId: string;
  cropName: string;
  cropEmoji?: string;
  unit: string;
  region: string;
  thresholdPct: number;
  direction: WatchDirection;
  baselinePrice?: number;
  lastAlertAt?: string;
  currentPrice?: number;
}

export interface FinancialEntry {
  id: string;
  type: 'income' | 'expense';
  category: string;
  amount: number;
  description: string;
  date: string;
}

export type NotificationType =
  | 'order_status'
  | 'payment_status'
  | 'produce_inquiry'
  | 'community_reply'
  | 'system'
  | 'price_alert';

export interface NotificationItem {
  id: string;
  userId: string;
  title: string;
  message: string;
  type: NotificationType;
  link?: string;
  isRead: boolean;
  createdAt: string;
}


export interface FieldGuide {
  id: string;
  scope: 'municipality' | 'platform';
  title: string;
  summary: string;
  topic: string;
  overview: string;
  materials: string[];
  steps: { title: string; details: string }[];
  warning?: string;
  coverUrl?: string;
  status: 'draft' | 'published' | 'archived';
  authorName: string;
  authorPosition?: string;
  readMinutes: number;
}
