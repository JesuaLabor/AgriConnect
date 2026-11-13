// Suggestions for a crop's optional emoji in the Platform Admin's catalog form. Emoji are data here, not interface chrome.
export const CROP_EMOJI_SUGGESTIONS = [
  '🌽', '🌾', '🍚', '🥔', '🍠', '🧅', '🧄', '🍅', '🍆', '🥬', '🥒', '🥕', '🌶️', '🫑', '🥦', '🍌', '🥭', '🍍',
  '🍋', '🍊', '🥥', '🍉', '🍇', '🍓', '🫘', '🥜', '🐟', '🐓', '🐖', '🐄', '🥚', '🍯', '🌱', '🌿',
];

// The picture of a listing that has no photo: the emoji of its crop, found from the name (English, Tagalog and Bisaya names). A crop with no
// emoji of its own (cassava, for one) gets a plain seedling and the listing's name is shown beside it, so a tile is never a wrong picture.
// The more specific names come first ("sweet potato" before "potato").
const CROP_EMOJI_BY_NAME: [string[], string][] = [
  [['sweet potato', 'kamote', 'camote'], '🍠'],
  [['potato', 'patatas'], '🥔'],
  [['corn', 'mais'], '🌽'],
  [['rice', 'palay', 'bigas', 'bugas', 'dinorado'], '🌾'],
  [['tomato', 'kamatis'], '🍅'],
  [['mango', 'mangga'], '🥭'],
  [['banana', 'saging', 'lakatan', 'saba'], '🍌'],
  [['ginger', 'luya'], '🫚'],
  [['onion', 'sibuyas', 'sibuyas'], '🧅'],
  [['garlic', 'ahos', 'bawang'], '🧄'],
  [['cabbage', 'repolyo', 'lettuce', 'pechay', 'petchay', 'mustasa'], '🥬'],
  [['eggplant', 'talong'], '🍆'],
  [['chili', 'chilli', 'sili', 'pepper'], '🌶️'],
  [['carrot', 'karot'], '🥕'],
  [['coconut', 'niyog', 'buko'], '🥥'],
  [['pineapple', 'pinya'], '🍍'],
  [['calamansi', 'kalamansi', 'lemon'], '🍋'],
  [['orange', 'dalandan'], '🍊'],
  [['watermelon', 'pakwan'], '🍉'],
  [['grape'], '🍇'],
  [['strawberry'], '🍓'],
  [['cucumber', 'pipino'], '🥒'],
  [['broccoli'], '🥦'],
  [['peanut', 'mani'], '🥜'],
  [['bean', 'sitaw', 'monggo', 'mungo', 'batong'], '🫘'],
  [['tilapia', 'bangus', 'fish', 'isda'], '🐟'],
  [['chicken', 'manok'], '🐓'],
  [['pig', 'baboy'], '🐖'],
  [['cow', 'baka', 'cattle'], '🐄'],
  [['egg', 'itlog'], '🥚'],
  [['honey', 'pulot'], '🍯'],
];
export function cropEmojiFor(cropName: string = ''): string {
  const c = cropName.toLowerCase();
  for (const [names, emoji] of CROP_EMOJI_BY_NAME) if (names.some((n) => c.includes(n))) return emoji;
  return '🌱';
}
