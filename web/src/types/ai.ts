export interface AiPreset {
  key: string;
  label: string;
  provider: string;
  baseUrl?: string;
}

export interface AiSettings {
  available: boolean;
  unavailableReason?: string;
  connected: boolean;
  enabled: boolean;
  provider?: string;
  preset?: string;
  baseUrl?: string;
  model?: string;
  hasKey: boolean;
  keyLast4?: string;
  supportsTools: boolean;
  dataMode: 'minimal';
  dailyTokenCap: number;
  maxDailyTokenCap: number;
  /** Member roles (farmer, buyer, supplier) the admin lets use the assistant. */
  memberRoles: string[];
  memberDailyTokenCap: number;
  lastTestAt?: string;
  lastTestOk: boolean;
  lastTestError?: string;
  presets: AiPreset[];
}

export interface AiSettingsPayload {
  preset?: string;
  baseUrl?: string;
  model?: string;
  /** Write-only: the server never sends it back. */
  apiKey?: string;
  enabled?: boolean;
  dailyTokenCap?: number;
  memberRoles?: string[];
  memberDailyTokenCap?: number;
}

export interface AiTestResult {
  ok: boolean;
  supportsTools: boolean;
  error?: string;
  models?: string[];
}

export interface AiUsage {
  todayTokens: number;
  dailyTokenCap: number;
  monthMessages: number;
  monthTokens: number;
  users: { name: string; messages: number; tokens: number }[];
}

export interface AiStatus {
  available: boolean;
  supportsTools: boolean;
  /** The admin, or staff the admin allowed: they are told why AgriBot is not usable yet (reason). */
  eligible?: boolean;
  reason?: string;
  /** A farmer, buyer or supplier: the smaller assistant. */
  /** The step-by-step guides this person may start. */
  guides?: { id: string; title: string }[];
  member?: boolean;
  /** A member must accept the notice before asking anything. */
  needsConsent?: boolean;
  notice?: string;
}

export interface AiConversation {
  id: string;
  title: string;
  createdAt: string;
  updatedAt: string;
}

/** A program AgriBot filled in for the person to review. A draft in the browser only: nothing is saved until they press Create. */
export interface AiProgramDraft {
  title: string;
  description?: string;
  agency?: string;
  type: 'application' | 'beneficiary_list';
  deadline?: string;
  eligibility?: string[];
  requiredDocuments?: string[];
}

/** One person AgriBot filled the invitation form in for. A draft in the browser only: nothing is sent until the person presses Send invitation. */
export interface AiInviteDraft {
  email: string;
  firstName: string;
  lastName: string;
  role: 'farmer' | 'buyer' | 'supplier';
  barangay?: string;
}

/** A button shown under an answer: open a page, or open the program form with a draft. It only navigates; it saves nothing. */
export interface AiAction {
  type: 'open_page' | 'prepare_program' | 'prepare_invite' | 'start_guide';
  label: string;
  page?: string;
  guide?: string;
  draft?: AiProgramDraft;
  /** Absent in a reopened conversation: invitee details are not kept. */
  invite?: AiInviteDraft;
}

export interface AiMessage {
  id?: string;
  role: 'user' | 'assistant';
  text: string;
  tools?: string[];
  actions?: AiAction[];
  createdAt?: string;
}

export interface AiPlatformState {
  connected: boolean;
  enabled: boolean;
  provider?: string;
  model?: string;
  disabledByPlatform: boolean;
  planAllows: boolean;
  tokens30d: number;
}

export type AiStreamEvent =
  | { type: 'conversation'; id: string }
  | { type: 'delta'; text: string }
  | { type: 'tool'; label: string }
  | { type: 'action'; action: AiAction }
  | { type: 'done'; conversationId: string; tokens: number }
  | { type: 'error'; message: string };
