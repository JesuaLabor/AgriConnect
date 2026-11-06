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
  /** Days assistant conversations are kept (the municipality's choice, at most maxRetentionDays). */
  retentionDays: number;
  maxRetentionDays: number;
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
  retentionDays?: number;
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
  /** Writes people confirmed through AgriBot this month, by tool. */
  actions?: Record<string, number>;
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

/**
 * A button shown under an answer: open a page, or open the program form with a draft. It only navigates; it saves nothing.
 * A `confirm_action` is a card for a write AgriBot proposed: nothing is saved until the person presses Confirm on it.
 */
export interface AiAction {
  type: 'open_page' | 'prepare_program' | 'prepare_invite' | 'start_guide' | 'confirm_action';
  label: string;
  page?: string;
  guide?: string;
  draft?: AiProgramDraft;
  /** Absent in a reopened conversation: invitee details are not kept. */
  invite?: AiInviteDraft;
  /** confirm_action: the pending action the Confirm button answers (the server keeps the details), and what it will do in plain words. */
  actionId?: string;
  summary?: string[];
}

export type AiActionState = 'pending' | 'running' | 'done' | 'failed' | 'cancelled' | 'expired';

/** Where a proposed action stands, or how it ended. */
export interface AiActionResult {
  status: AiActionState;
  message?: string;
  resultId?: string;
  /** A page key the browser maps to a path, to look at the result. */
  page?: string;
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
