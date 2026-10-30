# Plan: refine the Community Hub and My Profile (UI and UX)

Status: implemented with all five recommendations. Differences from the text above: the shell's outer box matches the breadcrumb's width and padding (so the left edge lines up at every screen width) with a 1040 px column inside; the About card replaced the About tab, so the section tabs are Posts and Crops/Products. While testing, a real bug turned up and was fixed: a member who had never filled in a profile got null lists in their own settings and the edit form crashed.

## 1. What I see in your two screenshots

**Image 1 (Community Feed)**
1. The page title, the tab bar and the breadcrumb start at the left edge of the page, but the post box and the feed are a centred column. So there are two left edges, and the tabs look detached from the content under them.
2. Under the category chips there is a third row with "Following", "Find people" and "10 posts". "Find people" is a search action and "Following" is a feed filter, but both look like the category chips and the post count floats beside them.
3. The page title ("Agricultural Community & Media Feed") and the breadcrumb ("Farmer Forum") use different names for the same place; the sidebar says "Community Hub".

**Image 2 (My Profile)**
1. The tab bar jumps: on the feed it starts at the page edge (x = 347); on the profile it sits inside the centred column (x = 607). Moving between tabs moves the tabs themselves.
2. There are two tab bars on one page: the Hub tabs (dark grey pill bar) and, further down, Posts / About / Crops (white pills). They look alike and compete.
3. Five buttons sit under the name (Edit profile, Account settings, Blocked people, Share profile, Find people) and the last one wraps onto a second row. Only "Edit profile" is a primary action; "Blocked people" and "Account settings" are rarely used and take the same visual weight; "Find people" does not belong in a person's header at all.
4. "Change cover" and "Remove" are two white pills floating on the photo; they cover part of the picture and shout.
5. The profile photo can be changed only through Account settings (two screens away), although it is the most visible thing on the page.
6. "About", the crops and "Open to" are hidden behind the About tab, so the first screen of a profile says little about the person. The big empty space to the right of the name is used only by the municipality card.
7. Posts / followers / following are plain text, not scannable.
8. A new, empty profile gives no guidance about what to fill in.

## 2. Principles I am designing to

- One left edge: the title, the tabs and the content share the same column on every Community page.
- One tab bar per level: Hub tabs on top, profile sections below, visibly different.
- One primary action per area; the rest are secondary or tucked in a menu.
- The first screen of a profile should already say who the person is and what they do.
- Large targets and plain words for older farmers; nothing important hidden behind an icon without a label.
- Works on a phone first (most users), then widens.

## 3. Proposed design

### 3.1 A shared page shell (all Community pages)
`CommunityShell`: one centred column, 1040 px wide on desktop, holding the title, the Hub tab bar and the page content. The tab bar is the same size and position on the feed, the guides and every profile. The breadcrumb stays as it is (it is part of the app layout) but its last item is renamed: "Feed", "Guides", "Profile".

### 3.2 Hub tab bar
Keep the segmented bar (it is familiar), but make it a real `<nav>` with `aria-current`, and make it **sticky** under the top bar on scroll, so you can always jump between Feed, Guides and My Profile. "Find people" becomes a search field or icon at the right end of this bar (it is a Hub-wide action, not a feed filter).

### 3.3 Feed header
One filter row: `All feeds | Crop Care | Pest Control | Market & Prices | Equipment | General` as today, and next to the post box a two-option switch `Everyone | Following`. The post count moves into the section label ("10 posts") or goes away; it is noise.

### 3.4 Profile header
```
+--------------------------------------------------------------+
| cover (3:1, soft dark gradient at the bottom)        [camera] |
|   ( photo with camera badge )                                 |
|  Name  [Farmer] [Verified]                  [ Edit profile ]  |
|  Headline                                                    ...|
|  Tubod, Lanao del Norte . Member since Aug 2026               |
|  4 posts   0 followers   0 following        Open to: [chips]  |
+--------------------------------------------------------------+
```
- **Primary button:** `Edit profile` on your own page; `Message` (primary) and `Follow` (secondary) on someone else's.
- **Secondary actions in one "More" menu** (a labelled button, not a bare icon): Share profile, Account settings, Blocked people (own page); Share profile, Block, Report (others). "Find people" leaves the header.
- **Cover:** one round camera button in the corner; it opens a small menu "Upload a picture / Remove". Default pattern stays.
- **Photo:** a small camera badge on the photo; one tap opens the file picker (uses the existing photo upload).
- **Stats:** three scannable counts. Posts jumps to the Posts section; followers and following stay as counts for now (the lists need new endpoints, see Phase 2 below).
- **Municipality:** stays as a small line with the place; the big card on the right goes away (the place is already in the line under the name).

### 3.3 Profile body: two columns on desktop
- **Left column (320 px):** About (bio), crops, "Open to", member since, municipality. This is what was hidden behind the About tab.
- **Right column:** section tabs, then the post box (own profile) and the posts.
- **Section tabs** switch to an underline style (different from the Hub pill bar): `Posts 4 | Crops 2` (About moves to the left column, so the tabs are Posts and Crops or Products). Sticky under the Hub bar.
- On a phone it is one column: header, About summary, tabs, posts.

### 3.4 Guidance for new profiles
On your own profile, a small card "Finish your profile" with three tick items (add a headline, add a cover, write about yourself) and a progress count; it disappears when done. It uses the existing fields only.

### 3.5 Loading and empty states
A skeleton of the header and a post card instead of "Loading profile…", so the page does not jump. A friendlier empty state for no posts ("Share a farm photo or a question").

### 3.6 Phone
- The Hub tab bar scrolls sideways with short labels (as now) and is sticky.
- The header buttons become: one primary button full width, and the "More" button next to it.
- The post box stays collapsed until tapped; the bottom navigation and the AgriBot button do not cover the Post button (extra bottom space).
- Breadcrumb hidden on phones (the tab bar already says where you are).

### 3.7 Consistency, accessibility, dark mode
- Same name everywhere: "Community Hub" (sidebar, breadcrumb, title).
- All new controls at least 44 px tall, keyboard reachable, visible focus; the menu opens with Enter and closes with Escape; tabs use `role="tablist"` properly.
- A dark-theme pass over the profile and the post cards (the post cards use fixed light colours today, so they glare in dark mode).

## 4. What changes in the code

| Area | Files |
|---|---|
| Shell and tabs | new `CommunityShell`; `CommunityTabs` (nav semantics, sticky, search slot); `CommunityHubPage`, `CommunityProfilePage` use the shell; `BreadcrumbTrail` labels |
| Header | `ProfileHeader` (new, split out of the page), `ProfileMoreMenu`, cover and photo upload controls |
| Body | `ProfileAboutCard`, `ProfileSectionTabs`, "Finish your profile" card, skeletons |
| Feed header | the filter row in `CommunityHubPage`: Everyone / Following switch, Find people moved |
| Styles | the profile CSS (`pf-*`) moves from an inline string to the stylesheet with dark-theme rules |

No backend change in this plan. (Follower and following lists would need two small endpoints; I left them out on purpose, see section 7.)

## 5. Order of work

1. Shell and tab bar (alignment, sticky, search slot), on the feed first. Screenshot comparison.
2. Profile header (primary action, More menu, cover and photo controls).
3. Two-column body, About card, section tabs.
4. Feed header (switch and search).
5. Skeletons, empty states, "Finish your profile".
6. Phone pass, then the dark-theme pass.
7. Tests and verification.

## 6. Tests

- **Playwright:** the Hub tab bar has the same position on the feed, the guides and a profile (bounding box equal, so it does not jump); header shows one primary action and a working More menu (Share, Block, Report, Account settings, Blocked people by role); changing the photo and the cover from the header; the About card shows bio and crops on the first screen; section tabs and sticky behaviour; Everyone / Following switch; Find people from the tab bar; skeleton then content; no sideways scroll at 390 px; keyboard use of the More menu (open, arrow, Escape).
- **Existing tests keep passing** (profile, social, posts, sidebar, close buttons).
- **Screenshots** before and after at desktop, tablet and phone widths, light and dark.

## 7. Risks and things I am leaving out

- This touches the two busiest community pages; the tests from the last refactor (feed and profile posts) protect the behaviour while the layout changes.
- A narrower shell changes how the feed looks on very wide screens; I would check it on 1280, 1440 and 1920 px.
- **Left out on purpose:** follower and following lists, a right-hand "people you may know" column, pinned posts, cover image cropping. Each is a good next step.

## 8. Decisions for you

1. **Shell width:** one 1040 px column for the title, tabs and content on all Community pages (my recommendation), or keep the feed full width and only fix the profile?
2. **Profile layout:** two columns on desktop with About on the left (my recommendation), or one column like now?
3. **"Find people"** as a search at the end of the Hub tab bar (my recommendation), or keep it as a button in the feed?
4. **"Finish your profile" card:** include it (I recommend it, it helps farmers who skip the profile), or leave it out?
5. **Sticky tab bar:** yes (my recommendation)?
