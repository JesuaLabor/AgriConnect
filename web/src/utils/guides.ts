/**
 * AgriBot's step-by-step guides. Each step points at a real part of the screen (a CSS selector) and says what to do there; the
 * person does every click themselves. The server decides who may start which guide (so nobody is offered a guide for something
 * they cannot do); the steps live here because they describe this app's screens.
 */
export interface GuideStep {
  /** Go to this page when the step starts (when the person is not already there). */
  route?: string;
  /** What to highlight. When it cannot be found (another screen, a phone, nothing to show yet) the step is shown as plain text. */
  target?: string;
  title: string;
  text: string;
  /** Move on by itself when the person clicks the highlighted element. */
  advanceOn?: 'click';
}

export interface Guide {
  id: string;
  title: string;
  steps: GuideStep[];
}

const nav = (to: string): string => `[data-guide="nav:${to}"]`;

export const GUIDES: Record<string, Guide> = {
  invite_person: {
    id: 'invite_person',
    title: 'Invite a farmer, buyer or supplier',
    steps: [
      { target: nav('/team'), title: 'Open Team & Invites', text: 'Click Team & Invites in the menu. On a phone, open the menu first (top left).', advanceOn: 'click' },
      { route: '/team', target: '#inv-first', title: 'Who are you inviting?', text: 'Type their first name here, then their last name in the next box.' },
      { target: '#inv-email', title: 'Their email', text: 'Enter the email address they use. The invitation link is sent there; it works once and lasts 72 hours.' },
      { target: '#inv-role', title: 'Their role', text: 'Choose whether they are a farmer, a buyer or a supplier.' },
      { target: '[data-guide="invite-send"]', title: 'You press Send', text: 'Check the name, email and role. When they are right, press Send invitation yourself. AgriBot never sends it for you.' },
    ],
  },
  approve_accounts: {
    id: 'approve_accounts',
    title: 'Approve new accounts',
    steps: [
      { target: nav('/lgu/approvals'), title: 'Open Account Approvals', text: 'Click Account Approvals in the menu. On a phone, open the menu first (top left).', advanceOn: 'click' },
      { route: '/lgu/approvals', target: '[data-guide="approvals-title"]', title: 'People waiting for you', text: 'This page lists the farmers, buyers and suppliers of your municipality. Use the status filter to show the ones pending approval.' },
      { target: '[data-guide="approve-button"]', title: 'Approve or reject', text: 'Check a person’s details, then press Approve or Reject. Only you decide. If nobody is waiting, there is no button to show yet.' },
    ],
  },
  create_program: {
    id: 'create_program',
    title: 'Post a government program',
    steps: [
      { target: nav('/programs/manage'), title: 'Open Manage Programs', text: 'Click Manage Programs in the menu. On a phone, open the menu first (top left).', advanceOn: 'click' },
      { route: '/programs/manage', target: '[data-guide="program-new"]', title: 'Start a new program', text: 'Press Post New Program. The form opens below.', advanceOn: 'click' },
      { target: '[data-guide="program-type"]', title: 'How do farmers take part?', text: 'A beneficiary list is a subsidy: you attach a PDF of the farmers who receive it and nobody applies. An application program lets farmers apply, and you review each application.' },
      { target: '[data-guide="program-title"]', title: 'Title and description', text: 'Give the program a clear title, then describe what farmers get and who it is for.' },
      { target: '[data-guide="program-deadline"]', title: 'Deadline', text: 'Set the last day farmers can apply. (Beneficiary-list programs have no deadline.)' },
      { target: '[data-guide="program-publish"]', title: 'You press Publish', text: 'Check everything. When it is right, press the Publish button yourself. Farmers of your municipality see it right away.' },
    ],
  },
  record_price: {
    id: 'record_price',
    title: 'Record a market price',
    steps: [
      { target: nav('/market-prices/manage'), title: 'Open Record Market Prices', text: 'Click Record Market Prices in the menu. On a phone, open the menu first (top left).', advanceOn: 'click' },
      { route: '/market-prices/manage', target: '#mp-crop', title: 'Choose the crop', text: 'Pick the crop from the catalog. If it is missing, you can ask the Platform Admin to add it.' },
      { target: '#mp-price', title: 'Price and unit', text: 'Enter the price and the unit (kg, sack, and so on). A price far from the usual one will ask you to confirm it.' },
      { target: '#mp-loc', title: 'Where it was recorded', text: 'Enter the market or trading post where you recorded it.' },
      { target: '[data-guide="price-publish"]', title: 'You press Publish', text: 'Check the numbers, then press Publish price yourself. You can edit or delete it later; every change is kept in the audit trail.' },
    ],
  },
  publish_guide: {
    id: 'publish_guide',
    title: 'Publish a field guide',
    steps: [
      { route: '/guides', target: '[data-guide="write-guide"]', title: 'Write a guide', text: 'On Learn & Field Guides, click Write a guide.', advanceOn: 'click' },
      { route: '/community/guides/new', target: '#g-title', title: 'Title and summary', text: 'Give the guide a clear title and a one or two sentence summary. They appear on the guide card.' },
      { target: '#g-overview', title: 'Overview', text: 'Say why the guide matters and when to use it.' },
      { target: '[data-guide="guide-steps"]', title: 'Steps', text: 'Add each step with a short title and what to do. Use Add a step for more. Optionally add materials and a safety warning below.' },
      { target: '[data-guide="guide-publish"]', title: 'You press Publish', text: 'Or Save as draft to finish later. A guide is visible to your municipality’s members only once you publish it; AgriBot never publishes for you.' },
    ],
  },
  read_audit: {
    id: 'read_audit',
    title: 'Read the audit trail',
    steps: [
      { target: nav('/lgu/audit'), title: 'Open the Audit Trail', text: 'Click Audit Trail in the menu. On a phone, open the menu first (top left).', advanceOn: 'click' },
      { route: '/lgu/audit', target: '[data-guide="audit-title"]', title: 'A record nobody can edit', text: 'Every important action is recorded here: who did what, and when. Entries cannot be edited or deleted. Use the filters to narrow by kind of action, outcome or date.' },
      { target: '[data-guide="audit-export"]', title: 'Export for a review', text: 'Choose a From and To date, then press Export CSV to download the entries for an official review.' },
    ],
  },
  connect_agribot: {
    id: 'connect_agribot',
    title: 'Connect your AI provider to AgriBot',
    steps: [
      { route: '/settings', target: '[data-guide="agribot-card"]', title: 'AgriBot’s settings', text: 'This card connects your own AI provider to AgriBot. It is optional, and you pay your provider directly.' },
      { target: '#ai-preset', title: 'Choose your provider', text: 'Pick OpenAI, Anthropic, Google Gemini, DeepSeek, xAI, or Meta Llama through Together AI.' },
      { target: '#ai-model', title: 'The model', text: 'Type the model name from your provider’s website (for Google, from Google AI Studio’s model list).' },
      { target: '#ai-key', title: 'Your API key', text: 'Paste your API key. It is stored encrypted and never shown again. A free Google Gemini key works.' },
      { target: '[data-guide="agribot-save"]', title: 'Save and test', text: 'Press Save and test connection and wait for the result.' },
      { target: '[data-guide="agribot-switch"]', title: 'Switch it on', text: 'When the test passes, press Switch on. (A Municipal / City Admin also gives staff the Use the AI assistant permission in Team & Invites.)' },
    ],
  },
  apply_program: {
    id: 'apply_program',
    title: 'Apply for a government program',
    steps: [
      { target: nav('/programs'), title: 'Open Gov’t Programs', text: 'Click Gov’t Programs in the menu. On a phone, open the menu first (top left).', advanceOn: 'click' },
      { route: '/programs', target: '[data-guide="programs-title"]', title: 'Open programs', text: 'These are the programs of your municipality. Some are beneficiary lists chosen by the municipality, so there is nothing to apply for.' },
      { target: '[data-guide="program-apply"]', title: 'Apply Now', text: 'Press Apply Now on the program you want. You will be asked for your RSBSA details and documents. Your municipality reviews it, and you can follow the status on this page.' },
    ],
  },
  follow_price: {
    id: 'follow_price',
    title: 'Follow a crop’s price',
    steps: [
      { target: nav('/market-prices'), title: 'Open Market Prices', text: 'Click Market Prices in the menu. On a phone, open the menu first (top left).', advanceOn: 'click' },
      { route: '/market-prices', target: '[data-guide="price-follow"]', title: 'Follow the crop', text: 'Choose a crop on this page, then press Follow. You pick how big a price move should notify you (5, 10, 20 or 30 percent) and whether to hear about rises, falls or both.' },
    ],
  },
};

export const AGRIBOT_GUIDE_EVENT = 'agribot-guide-start';

/** Starts a guide. Returns false for an id this app does not have. */
export const startGuide = (id: string): boolean => {
  if (!GUIDES[id]) return false;
  window.dispatchEvent(new CustomEvent(AGRIBOT_GUIDE_EVENT, { detail: { id } }));
  return true;
};
