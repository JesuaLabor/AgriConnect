import {
  ArrowDownLeft, ArrowUpRight, SlidersHorizontal,
  Archive, Ban, Banknote, Bell, BookOpen, Bookmark, Bug, Building2, Calculator, Calendar, Camera, ChartColumn, ChevronDown, ChevronLeft, ChevronRight, Circle,
  CircleCheck, CircleDollarSign, CircleHelp, CircleX, ClipboardList, Clock, CreditCard, Download, Droplets, Eye, EyeOff,
  FilePen, FileText, FlaskConical, Flag, Gift, Globe, GraduationCap, Hammer, Heart, Hourglass, House, IdCard, Image,
  Info,
  KeyRound, Landmark, Laptop, Leaf, Lightbulb, Link, Lock, LockKeyhole, LogOut, Mail, Map, MapPin, Maximize2, Megaphone,
  MessageCircleText, MessageSquare, NotebookText, Package, PartyPopper, Paperclip, Pause, Pencil, Phone, Pin, Plus, Receipt, RefreshCw,
  Rocket, Scale, ScrollText, Search, Send, Settings, ShieldCheck, ShoppingBag, ShoppingBasket, ShoppingCart,
  Smartphone, Sparkles, Sprout, Store, Sun, Syringe, Tag, Timer, Trash2, TrendingDown, TrendingUp, Tractor, Truck, TriangleAlert, Undo2, User,
  UserRoundGroup, Users, Video, Wallet, Wheat, Wrench, X, Zap,
} from 'lucide-react';
import type { LucideProps } from 'lucide-react';

// Semantic names, so a glyph can be swapped in one place. Produce/crop emoji are intentionally not here.
const ICONS = {
  arrowIn: ArrowDownLeft, arrowOut: ArrowUpRight, trendDown: TrendingDown,
  approved: CircleCheck, close: X, attach: Paperclip, bag: ShoppingBag, bank: Landmark, basket: ShoppingBasket, bell: Bell,
  blocked: Ban, bolt: Zap, book: BookOpen, bookmark: Bookmark, bug: Bug, building: Building2, calculator: Calculator,
  calendar: Calendar, camera: Camera, card: CreditCard, cart: ShoppingCart, cash: Banknote, celebrate: PartyPopper,
  chart: ChartColumn, clock: Clock, community: UserRoundGroup, crop: Wheat, delivery: Truck, dot: Circle, download: Download, edit: Pencil, farmer: Wheat,
  file: FileText, flag: Flag, flask: FlaskConical, fund: CircleDollarSign, gift: Gift, globe: Globe,
  government: Landmark, graduation: GraduationCap, heart: Heart, help: CircleHelp, hide: EyeOff, home: House,
  id: IdCard, image: Image, info: Info, key: KeyRound, laptop: Laptop, leaf: Leaf, ledger: NotebookText, link: Link,
  list: ClipboardList, location: MapPin, lock: Lock, logout: LogOut, mail: Mail, map: Map, megaphone: Megaphone,
  message: MessageCircleText, comment: MessageSquare, mobile: Smartphone, money: Wallet, note: FilePen, package: Package, filter: SlidersHorizontal, pause: Pause,
  pending: Hourglass, phone: Phone, pin: Pin, receipt: Receipt, refresh: RefreshCw, rejected: CircleX,
  rocket: Rocket, scale: Scale, scroll: ScrollText, search: Search, secure: LockKeyhole, seedling: Sprout,
  send: Send, settings: Settings, shield: ShieldCheck, sparkles: Sparkles, store: Store, sun: Sun, syringe: Syringe,
  tag: Tag, timer: Timer, tip: Lightbulb, tools: Hammer, tractor: Tractor, trash: Trash2, trend: TrendingUp,
  previous: ChevronLeft, next: ChevronRight, down: ChevronDown, plus: Plus, archive: Archive, expand: Maximize2,
  undo: Undo2, user: User, users: Users, video: Video, view: Eye, warning: TriangleAlert, water: Droplets, wrench: Wrench,
} as const;

export type IconName = keyof typeof ICONS;

interface IconProps extends Omit<LucideProps, 'ref'> {
  name: IconName;
}

/**
 * Inline SVG icon. Defaults to `1em` so it scales with the surrounding text (a `fontSize: '3rem'` wrapper
 * still gives a 3rem icon) and inherits the text colour, which keeps dark mode working. Decorative by default;
 * an icon-only button needs an `aria-label` on the button itself.
 */
export const Icon: React.FC<IconProps> = ({ name, size = '1em', style, ...rest }) => {
  const Glyph = ICONS[name];
  return <Glyph size={size} aria-hidden="true" style={{ verticalAlign: '-0.125em', flexShrink: 0, marginInline: '0.1em', ...style }} {...rest} />;
};
