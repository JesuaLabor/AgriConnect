# Plan: one place for your own posts (My Profile), no separate "My Posts" tab

Status: implemented with all four recommendations (post box in the feed and on your profile, staff get it too, visitors can react and comment, `#myposts` redirects). The hub page went from about 2,630 to about 650 lines.

## 1. Do I agree?

**Yes to both ideas.** My Posts and the Posts tab of My Profile show the same thing (your posts), so two places confuse people ("where do I look?"), and the profile is where people expect their own activity (LinkedIn, Facebook). The post box (composer) belongs on your own profile for the same reason: you can write from where you read your posts.

But the two places are **not equal today**, so we cannot just delete the tab:

| | "My Posts" tab (hub) | Posts tab of My Profile |
|---|---|---|
| Edit and delete your post | yes | no |
| React (like, etc.) and see who reacted | yes | no (only counts) |
| Open comments, reply, view the thread | yes | no (only a link to the post) |
| Share | yes | no |
| Write a new post | no (the post box is on the Community Feed tab) | no |

So the work is: make the profile's Posts tab as capable as My Posts, add the post box, then remove the tab. If we removed the tab first, people would lose editing and deleting their posts.

## 2. What the screens become

**Community Hub tabs:** `Community Feed | Learn & Field Guides | My Profile` (My Posts removed). The hub tab bar is also shown at the top of the profile page (today the profile page has no tab bar, so from your profile you cannot see where you are in the Hub; image 3). "My Profile" is highlighted when you are on your own profile.

**My Profile (your own page), top to bottom:** cover and header (as now), the tab bar of the hub, **the post box** (same as image 2: avatar, "What's happening on your farm?", Photo, Video, category, Post Update), then the Posts / About / Crops tabs. Posts shows each post as a full post card (reactions, comments, share, edit and delete).

**Someone else's profile:** no post box. Their posts are full post cards too (you can react and comment from their profile, as on LinkedIn); edit and delete never appear on other people's posts.

**Community Feed:** unchanged for the reader. The post box stays there too (your picture 2 says "also"), because most people post from the feed.

Old links: `/community#myposts` (bookmarks, any saved link) redirect to `/community/profile`.

## 3. How to build it without breaking the feed (this is the real work)

`CommunityHubPage.tsx` is about 2,600 lines. The post card, the post box and all their handlers (react, comments, share, edit, delete, upload) are written inline in it, and My Posts has its own copy of the card. Copying that code into the profile page would make three copies. So:

1. **Lock today's behaviour with tests first.** Playwright tests for the feed as it is now: post with text, post with a photo, react, comment, edit, delete, share. Plus before/after screenshots of the feed.
2. **Extract, do not rewrite** (no visual change):
   - `components/community/PostCard.tsx`: one post card with props `post`, `canManage` (edit and delete), and the callbacks. It replaces both the feed card and the My Posts card, which are near-duplicates.
   - `components/community/PostComposer.tsx`: the post box with its state (text, title, category, photo or video, upload progress, publish).
   - `components/community/usePostActions.ts`: the shared behaviour (optimistic reactions with rollback, inline comments, delete, edit, share, reaction list) so the hub and the profile do exactly the same.
   - `components/community/CommunityTabs.tsx`: the tab bar, used by the hub and the profile page.
3. **Use them on the profile:** own and other people's posts render `PostCard`; the composer renders only when `profile.isMe`. A new post is added at the top of the list without reloading, and the post count updates.
4. **Remove My Posts:** the tab, its state, its loading code, its card copy, and the `#myposts` handling (replaced by the redirect). The hub file gets shorter (roughly 600 to 800 lines fewer).

## 4. Backend

No change needed. `GET /api/community/profiles/{id}/posts` already returns each post with `isUpvotedByMe` and `myReaction`, and comments, reactions, edit, delete and share use the existing endpoints. `POST /api/community/posts` is the same one the feed uses.

## 5. Recommendations and extra decisions

1. **Keep the post box in both places** (feed and own profile), as you wrote. Collapsed by default, expanding when you click it, as today.
2. **Staff accounts:** staff already post in the feed. Their profile is minimal (title and municipality), but the post box and their posts should still be on it, so the feed and the profile behave the same. Editing the "About" stays disabled for staff as now.
3. **Other people's posts on a profile get reactions and comments** (not read-only). Otherwise a visitor would have to go back to the feed to respond.
4. **Page length:** with the post box and full cards the profile gets long. Posts load 10 at a time with "Show more posts" (already so).
5. **Optional, not in this plan:** filter chips on the Posts tab (All, Photos, Videos) and a "pinned post". I would leave them for later.
6. **Mobile app:** it has no "My Posts" tab, so no change there.

## 6. Tests

- **Before the refactor (safety net):** feed tests listed in section 3.1.
- **After:** the same feed tests still pass; on My Profile you can write a post (text, and with a photo) and it appears at the top; edit it; delete it; react and comment on it; on another person's profile you can react and comment but see no edit, no delete and no post box; the hub tab bar shows on the profile with My Profile highlighted; `/community#myposts` lands on `/community/profile`; there is no "My Posts" tab anywhere; phone-width screenshot of the profile with the post box open.
- The existing profile, sidebar and close-button tests keep passing.

## 7. Risks

- **The refactor of a large file** is the main risk (a behaviour lost in the move). Mitigated by the tests first, small steps (card, then composer, then actions), a full test run after each step, and screenshots compared before and after.
- **Two post lists to keep in sync** (feed and profile): the shared `usePostActions` hook and `PostCard` remove the duplication that caused this problem.
- **Reaction and comment state** is per list; both pages use the same hook, so each page keeps its own state and they do not interfere.

## 8. Order of work

1. Feed regression tests and baseline screenshots.
2. Extract `PostCard` and `usePostActions`; use them in the feed; tests.
3. Extract `PostComposer`; use it in the feed; tests.
4. `CommunityTabs`; use it in the hub and the profile; redirect `#myposts`.
5. Profile page: composer for yourself, full post cards for everyone.
6. Delete the My Posts tab and its code.
7. New profile tests, full verification (Go, Playwright, builds, lint, emoji and close-button checks), screenshots.

## 9. For you to decide

1. **Keep the post box in the feed too** (my recommendation), or only on the profile?
2. **Staff:** post box on their profile as well (my recommendation)?
3. **Visitors can react and comment from someone's profile** (my recommendation), or keep other people's profiles read-only?
4. **Redirect old `#myposts` links** to My Profile (my recommendation)?
