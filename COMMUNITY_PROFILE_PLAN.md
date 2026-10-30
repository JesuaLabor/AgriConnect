# Plan: public profile pages in the Community Hub ("My Profile")

Status: Phase 1 implemented (profile page, My Profile tab, clickable authors in posts, shared posts, comments and the produce/supply detail modals, editing, `visibility`, tests). Decisions taken: all signed-in members by default; staff minimal; cover is a default pattern for now (upload in Phase 2); Follow in Phase 3; My Posts kept next to My Profile for now. Phase 2 and 3 are implemented too: cover upload with default pattern, open-to chips, Crops/Products tab, current author names on posts, Follow with a Following filter, Block, Report (Platform Admin page, audited), people search, and a read-only mobile screen. Not done: Follow notifications, per-post reports, and editing from the mobile app.

## 1. Is it possible?

Yes. Everything it needs already exists:

- Posts and comments already store `authorId`, so an avatar or name can link to a person.
- Users already have a photo (`photoUrl`), a role, a verified flag, a place (region, province, municipality, barangay), a join date and, for staff, a job title (`position`).
- The image upload endpoint (`/api/upload`, 10 MB for images) and the chat (Message button) already exist.
- Sidebar highlighting (just fixed) already keeps "Community Hub" selected for any page under `/community`.

What is missing: a safe public view of a user, a place to edit it, the page itself, and the clickable entry points.

## 2. What the person sees (modelled on your LinkedIn screenshot)

```
+---------------------------------------------------------------+
|  cover image (3:1)                                  [change]  |
|  (  avatar  )                                      [Edit]     |
|  Name  [Role badge] [Verified]                  Municipality  |
|  Headline (one line)                            card          |
|  Municipality, Province  .  Member since 2025                 |
|  [Message]  [Share profile]   Open to: [Selling produce]      |
+---------------------------------------------------------------+
|  Posts | About | Crops/Products            (tabs)              |
+---------------------------------------------------------------+
```

- **Cover:** a picture (uploaded) or a default green pattern.
- **Avatar:** large circle overlapping the cover (the existing profile photo).
- **Name line:** name, role badge (Farmer, Buyer, Supplier, or the staff job title), the Verified badge (existing `isVerified`).
- **Headline:** one line the person writes, for example "Rice and corn farmer, Valencia City" (80 characters).
- **Location:** municipality and province only. The barangay is shown only if the person switches it on.
- **Open to chips** (the "Open to work" idea, made for this platform): Farmer "Selling produce", Buyer "Looking to buy", Supplier "Selling supplies". One tap on or off.
- **Right card** (like DEVCON and the college in your screenshot): the person's municipality.
- **Buttons:** Message (opens the existing chat) for other people; Edit profile and Share profile (copy link) for yourself.
- **Tabs:**
  - Posts: that person's community posts, newest first.
  - About: the longer bio (500 characters), crops grown (tags), member since.
  - Crops (a farmer's available listings) or Products (a supplier's catalogue), with the same cards as the marketplace.

On a phone the cover shrinks, the avatar stays overlapped, and the tabs scroll sideways. Buttons are large for older users.

## 3. How people reach it

1. **My Profile tab** in the Community Hub (next to Community Feed, Learn & Field Guides, My Posts). Address `/community/profile`.
2. **Click anyone's avatar or name** on a post, a comment, a shared post, a marketplace card (seller), the chat header, and the order screens. Address `/community/profile/:userId`.
3. A profile link can be copied and pasted in chat. It opens only for signed-in people.

Recommendation: fold "My Posts" into the Posts tab of My Profile (a "Mine" filter) so there is one place for your own activity; keep the old tab as a shortcut for one release.

## 4. Privacy and safety (the important part)

"Anyone can look at your profile" needs rules, because many users are farmers and some are municipal staff.

**Who can view:** only signed-in, approved accounts. Never anonymous visitors. (Today the posts list is readable without signing in; profiles are stricter on purpose.) A pending, rejected or suspended account has no profile (404).

**What is shown (an allow-list DTO, never the user record):**
name, photo, cover, headline, bio, role, verified flag, municipality and province, barangay only if allowed, member since, crops tags, "open to" chips, public posts, available listings or products. For staff: job title and municipality only.

**Never shown, by construction:** email, phone, address, GCash/Maya/bank details and QR codes, RSBSA number, farm size, applications, permissions, tenant id, status internals. The public view is built as a new small struct with only the fields above, so a field added to `User` later is private by default. A test marshals the DTO and fails if any private field name appears.

**Controls the owner has** (all optional, safe defaults):
- Show my barangay (default off).
- Who can see my profile: "All AgriConnect members" (default, because the community and marketplace are platform-wide) or "Only members of my municipality".
- Remove cover, headline or bio at any time.

**No "who viewed my profile".** Recommendation: do not track or show profile views. Visiting must not be a way to watch people, and it avoids storing more personal data.

**Contacting:** only through the existing chat. The chat rules stay (for example the Platform Admin and municipal accounts cannot start a chat about a listing).

**Abuse:** at launch, rate limit profile reads per user (for example 60 a minute) and provide no list-all-users or search endpoint, so profiles cannot be scraped. Phase 3 adds Block and Report (see section 8).

**Staff and the multi-tenant rule:** profile reads are not governance data, so they do not use `authorize(...)`; the visibility rule above is the check, and the server decides it from the stored user, never from the request. Municipality staff and admins appear with job title and municipality only. No programs, applications, audit entries or counts of a municipality's accounts appear.

**Data Privacy Act (RA 10173):** a short notice on the Edit profile screen ("Your name, photo and what you write here can be seen by other AgriConnect members") and a "Hide my profile details" switch. This is a recommendation to review with whoever handles your compliance.

**Text safety:** bio and headline are plain text (rendered as text, never HTML), trimmed, length-limited, with control characters removed. Images go through the existing upload checks (type and size).

**AgriBot:** profiles are not given to the assistant (its minimal-data rule stays).

## 5. Data model

Add one embedded block on the user document:

```
profile: {
  headline        string (80)
  bio             string (500)
  cover_url       string
  open_to         []string   // allowed values depend on role
  crops           []string   // up to 10 tags, farmers
  show_barangay   bool       // default false
  visibility      "members" | "municipality"   // default "members"
}
```

- No migration needed: users without the block get the defaults.
- `PUT /api/profile/public` edits it; only the signed-in person's own block can be changed (the id comes from the token, never the request).
- **Stale author names on posts:** posts keep a copy of the author's name and photo from the day they were written, so a new photo does not appear on old posts. Recommendation: the post list resolves name and photo from the user at read time (one batched lookup per page), while the staff job title keeps the "as of the event" rule from CLAUDE.md. The profile page itself always reads live data.

## 6. API (all signed-in, approved accounts)

| Method and path | Purpose |
|---|---|
| `GET /api/community/profiles/{id}` | the public profile DTO, `isMe`, counts of posts and listings; 404 if hidden, pending or suspended |
| `GET /api/community/profiles/{id}/posts?cursor=` | that person's posts (paged) |
| `GET /api/community/profiles/{id}/offers` | a farmer's available listings or a supplier's products (reuses the existing queries, filtered by owner) |
| `PUT /api/profile/public` | edit own headline, bio, crops, chips, show-barangay, visibility |
| `POST /api/profile/cover` | set or remove own cover (image through `/api/upload`, then saved here) |

Layering as in the project: router, handler, `ProfileService` (new), repository, models. No database access in handlers. New service file `service/profile_service.go`.

## 7. Web work

- `pages/CommunityProfilePage.tsx` plus small components: `ProfileHeader`, `ProfileAbout`, `ProfileOffers`, `EditProfileModal` (uses the shared `Modal` and `CloseButton`).
- A reusable `<UserLink userId name photoUrl>` that wraps an avatar or name as a link, used in `CommunityHubPage` (posts, comments, shared posts), the marketplace cards, the chat header and order screens.
- `api/profile.ts`, `types/profile.ts`.
- Cropping: the avatar and cover are cropped client-side to a square and a 3:1 rectangle and resized before upload, so large phone photos do not waste data.
- Icons from the shared `Icon` map (no emoji); share link uses the existing toast.
- Mobile PWA (separate app): Phase 3, a read-only profile screen.

## 8. Phases

**Phase 1 (core, recommended first):** profile DTO and endpoints, edit own profile (headline, bio, crops, barangay switch), the profile page with Posts and About, clickable avatars and names, the My Profile tab, Message button, tests.
**Phase 2:** cover upload and default cover, "open to" chips, Crops/Products tab, "only my municipality" visibility, share link, read-time author names on posts.
**Phase 3:** Follow (with a followers count instead of "500+ connections"; follows only change what shows in a "Following" feed filter), Block and Report (a blocked person cannot open your profile or message you; reports go to the Platform Admin queue), people search by name inside the community, mobile PWA screen.

Rough size: Phase 1 is a medium feature (one new backend service, about 6 endpoints, one new page and a shared link component, about 25 tests). Phases 2 and 3 are each smaller than Phase 1.

## 9. Tests

- **Go (service and router):** the DTO never contains private fields (marshalled and scanned for email, phone, gcash, maya, bank, rsbsa, address, tenant id); anonymous gets 401; pending, rejected and suspended accounts give 404; "municipality only" hides a profile from another municipality and shows it to the same one; you can edit only your own profile; length limits and control-character stripping; pagination of posts; a Platform Admin and staff profile show only title and municipality; the router test that every new route needs a token.
- **Mutation checks** on the visibility and private-field guards.
- **Playwright:** click an avatar in the feed and land on the right profile; edit your own profile and see it; the page text never contains the user's email, phone or payment details (a seeded user with all of them); another person's profile has no Edit button; farmer shows Crops, supplier shows Products; phone-width screenshot; sidebar keeps Community Hub selected.

## 10. Risks

- **Over-sharing by accident:** reduced by the allow-list DTO and the test above.
- **Harassment or unwanted attention:** reduced by sign-in only, no view tracking, chat-only contact, municipality-only option; Block and Report are in Phase 3 and I would not skip them for long.
- **Low-tech users:** every field is optional and the page is useful with only a name, photo and place; defaults are the safe ones.
- **Old posts show old photos** until read-time author lookup is added (Phase 2).

## 11. Decisions for you

1. **Name:** "My Profile" for your own page and "Profile" for others' pages. OK?
2. **Who can view by default:** all signed-in members (recommended), or only your own municipality?
3. **Staff and municipal admins:** show a minimal profile (job title and municipality) as I propose, or hide staff profiles completely?
4. **Cover:** uploaded picture with a default pattern (recommended), or pattern choices only to avoid uploads?
5. **Connections:** start with Follow in Phase 3 (recommended) or leave it out entirely?
6. **My Posts tab:** fold it into My Profile (recommended) or keep both?
7. **Profile view tracking** ("who viewed you"): I recommend none. Agree?
8. **Verified badge:** keep its current meaning (verified by the municipality) and show it on the profile?
