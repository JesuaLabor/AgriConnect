# Plan: use the "message-circle-text" icon everywhere a message icon is shown

Status: **proposed, for review. Nothing is changed yet.**

## 1. What you asked for
The message button in the top bar (image 2, next to the bell) shows a plain square speech bubble. You want the Lucide icon **message-circle-text** (a round bubble with three text lines, image 1) there, and in every other place the project shows a message icon.

## 2. What is in the code today (checked)
- Icons come from one place per app: `web/src/components/Icon.tsx` and its copy `mobile/src/components/Icon.tsx`. Both map the semantic name `message` to Lucide's `MessageSquare` (the square bubble).
- The name `message` is used **42 times** through `<Icon name="message" />`: 33 in the web app and 9 in the phone app. The top bar's message button, the "Comment" button of a post, the mobile bottom tab "Community", the notification bell's empty state, the Messages page, the floating chat dock, the help and support dialog, profile and share dialogs, dashboards, and the marketplace "Chat" buttons are all among them.
- There is **no other message glyph** in the project: no inline SVG chat bubble, no separate icon set, no chat emoji (the emoji guard already forbids them). So one change covers everything.
- `lucide-react` 1.62.0 (the version both apps use) already contains `message-circle-text`; its React name is `MessageCircleText`. No new dependency.

## 3. The change (small, in one place per app)
1. In `web/src/components/Icon.tsx`: import `MessageCircleText` instead of `MessageSquare` and map `message: MessageCircleText`.
2. Do exactly the same in `mobile/src/components/Icon.tsx` (CLAUDE.md requires the two files to stay in step).
3. Remove the now-unused `MessageSquare` import from both files.
4. Add one line to `CLAUDE.md` (UI icons rule): "the `message` icon is Lucide `message-circle-text`", so nobody reintroduces the square one.

All 42 usages follow automatically. The semantic name `message` stays, so no page, test or label needs editing. Alternative considered and rejected: adding a new name (for example `chat`) and renaming all 42 uses. That is more edits for no benefit.

## 4. Things to check, because the icon is busier than the old one
- **Small sizes.** The new icon has three text lines inside the bubble. At 24 px it is clear; in tight places (the post action buttons at about 13 px, the phone's bottom tab, badges) the lines can blur. I will look at each size and, if the lines blur at the smallest ones, report them to you instead of mixing two icons.
- **Weight and alignment.** Same stroke width and 24 px grid as the other Lucide icons, so it should sit level with its label; I will check the buttons that pair the icon with text ("Comment", "Chat", "Messages").
- **Dark mode and the active tab.** The icon uses the current text color, so it follows both themes; I will check the phone's selected tab color.

## 5. Verification
- `tsc`, build and lint for web and mobile; `node scripts/check-emoji.mjs` and `check-close-buttons.mjs`.
- Screenshots before and after (light and dark, desktop and phone width) of: the top bar button, a post's action row, the notification bell empty state, the Messages page, the floating chat dock, the phone's bottom tab bar and post actions.
- The end-to-end suite subsets that touch these screens (community, messages, chat, accessibility and the two screen-reader-tree specs). The icons are decorative and the buttons keep their names, so no test should change; if one does, that is a finding.

## 6. Risk and rollback
Very low. A two-line change per app, no data or API involved. Rollback is reverting one commit.

## 7. Decisions for you
| # | Question | Recommendation |
|---|---|---|
| 1 | Use the new icon in all 42 places, including "Comment" buttons and empty states, not only the top bar? | Yes, as you asked: one consistent message icon |
| 2 | If it blurs at the smallest sizes (under about 14 px), keep it anyway or use a larger size there? | Use a slightly larger size there instead of a different icon |
| 3 | Add the CLAUDE.md note about which icon `message` is? | Yes |
