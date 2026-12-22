# Data inventory (personal data AgriConnect stores)

Written for P6 of `SECURITY_HARDENING_PLAN.md`. It is the list that the data export, the deletion/anonymization flow, retention and log masking are built from. **When a collection or a personal field is added, add it here in the same commit.** Names use the Mongo collection and `bson` field.

Roles: **member** = farmer, buyer, supplier. **Team** = Municipal/City Admin and LGU staff of one municipality (tenant). **Platform** = the Platform Admin.

## 1. People and their sign-in

| Collection | Personal data | Who can read it | Kept | Notes |
|---|---|---|---|---|
| `users` | `email`, `first_name`, `last_name`, `phone` (E.164, unique), `address`, `barangay`, place codes, `photo_url`, payment accounts (`gcash_*`, `maya_*`, `bank_*`, QR images), profile (`headline`, `bio`, `crops`), `position` (staff), last sign-in time | the person; their municipality's team (not payment details); the other side of an order (phone, address, payment details only); community profile shows an allow-list only (`models.PublicProfile`) | until deleted | `password` (bcrypt), `mfa` (TOTP secret sealed with `internal/secret`, recovery codes as SHA-256), `token_version`, `ai_consent` are secrets or internal and are never exported or sent |
| `sessions` | `ip`, `user_agent`, refresh-token hash | the person ("Where you are signed in") | 12 h to 14 days, TTL | |
| `password_reset_tokens` | token hash per person and purpose (invite, verify, reset) | nobody | until used or expired, TTL | |
| `push_subscriptions` | a device address from the person's browser (the push service's URL, a secret) and two keys for encrypting to it; the service's host name is kept separately for the export | nobody (never sent to clients or logged; the export shows the host and the date) | until the person turns notifications off, signs out on that phone, the push service reports the device gone, or the account is deleted (at most 5 devices per person) | an address belongs to one person at a time; deletion removes them |
| `login_attempts` | e-mail (as the lockout key) and client address, counters | nobody | 15 minutes to 1 hour, TTL | also holds rate-limit counters |
| Redis (only when `REDIS_URL` is set) | rate-limit counters keyed by client address; live-event messages (a person id and a kind, no text); cache-invalidation messages (user or session ids); a push-burst marker (person id) | nobody | the rate-limit window (about a minute) / 3 s; messages are not stored | rebuildable, holds nothing that is not also in MongoDB; use a private network and a password |

## 2. Things people write or do (kept with the person's name as a COPY)

These copy the person's name or picture into the record, so a rename or deletion has to reach them.

| Collection | Personal data | Copies of identity | Notes |
|---|---|---|---|
| `community_posts`, `community_comments` | text, photo or video, reactions | `author_name`, `author_photo_url` (shown current from `users` at read time; the stored copy is a fallback) | |
| `community_follows`, `community_blocks` | who follows / blocks whom | none | |
| `community_reports` | reporter note, resolution note | `reporter_name`, `target_name` | reviewed by the Platform Admin |
| `conversations`, `chat_messages` | message text, images, who talked to whom, listing/order context | `participants[].name`/`photo_url`, `sender_name`, `sender_photo` | **no retention yet** |
| `notifications` | message text addressed to one person | none | **no retention yet** |
| `produce_listings` | farm photos, description, location | `farmer_name` (`farmer_phone` is no longer written or sent) | |
| `produce_transactions` | delivery address, contact message, payment reference and **payment proof (a private picture, see below)**, amounts | `buyer_name`, `farmer_name` | financial record: kept (see section 5) |
| `supply_products` | description, images | `supplier_name` | |
| `supply_orders` | delivery address, payment note and **payment proof (a private picture)**, amounts | `buyer_name`, `supplier_name` | financial record |
| `financial_entries` | a farmer's own income and expense notes | none | private to the owner |
| `farm_activities` | a farmer's own farm calendar: what work was planned or done, on which day, the crop and a note | none | private to the owner |
| `farms` | a farmer's marked farm: **name, outline (corners as longitude/latitude), area, barangay and municipality codes, crops, consent time**, the team's decision (who decided as an id, when, the reason shown to the farmer) and the automatic checks (shown only to the team) | none (the owner is `farmer_id`) | private to the owner while a draft; after the farmer sends it, readable by the municipality's `farms.verify` holders and tenant admin only (never the Platform Admin); kept until the farmer deletes a draft or sent-back farm or deletes the account (all farms are then deleted); every list/export view by the team is audited without outlines. **Assisted marking:** `assisted_by` (the verifier's id) and `assisted_at` on a draft a verifier marked with the farmer present; the verifier reads and changes only their own unsent assisted drafts, the owner is told only that it was assisted (never who), the export column `assisted` is yes/no; deleted with the farm |
| `farmDrafts` (IndexedDB on the phone, not the server) | farm draft outline: **name, crops and corners (longitude/latitude)** of a farm the farmer could not save for lack of connection | none | on the farmer's phone only, until it is saved (then deleted), sign-out, or a different person signs in (`clearUserData`); never sent anywhere except as the farmer's own draft farm by their press; never in `apiCache` |
| `price_watches` | the crops a member follows | none | |
| `program_applications` | `farmer_name`, **`farmer_phone`**, place, `crops_grown`, **`rsbsa_number`**, farm size, documents | name, phone, place of the applicant at the time of applying | government-program record; the RSBSA number lives here, not on `users`. `submitted_docs` holds titles and notes plus at most one RSBSA card photo as a PRIVATE address (kind `rsbsa_card`, see Private pictures); public addresses and embedded base64 pictures are refused. Applications made before this change may still hold a public `/uploads` address or a base64 picture: they stay readable and are not migrated |
| `government_programs` + GridFS `program_lists` | beneficiary-list PDF (names of beneficiaries) | | tenant-scoped; never public; **stored unencrypted today** |
| `guides` | author name and job title | `author_name`, author position as of publishing | written by staff |
| `crop_requests` | note | `requested_by_name`, `tenant_name` | |
| `market_prices` | price records | the recorder's name only inside the audit trail | |

**Private pictures.** A payment proof (buyer), a payment QR code (seller, on `users`) and an RSBSA card photo (farmer, kind `rsbsa_card`, in `program_applications.submitted_docs`; shown, signed, to the applicant and the applicant's municipality reviewers only; the Platform Admin's application list shows the text "RSBSA card attached" instead, never a link) are not in the public uploads folder. They are cleaned pictures stored sealed (AES-GCM, bound to owner, kind and file) in the GridFS bucket `private_files`; a record keeps the plain address `/api/files/<id>`; every answer that shows the record to someone allowed to see it carries a link signed for 30 minutes (`internal/privatefile`, `models/private_links.go`), and `GET /api/files/{id}` opens a picture only with a valid signature. Only farmers, buyers and suppliers can upload them, and a record accepts only a picture the same person uploaded for that purpose. The export (`/api/me/export`) lists the addresses of nothing and does not include these pictures; deletion removes them.

**Farm evidence (high sensitivity: ownership documents).** A farmer may attach up to 5 photos or PDFs to a farm (`farms.evidence`: private address, display name, kind, time; the address is plain in the database and leaves only inside a 30-minute signed link). The files are sealed in GridFS `private_files` (kind `farm_evidence`, owner = the farmer, same encryption as payment pictures), photos re-encoded without metadata, PDFs malware-scanned and kept as they came and served only as a download. Readable by the owner and the farm's municipality verifiers (`farms.verify`, tenant admin); never the Platform Admin. Removed when the farmer detaches the file, deletes the farm, or deletes the account (`deletePrivateFiles` by owner). The export lists them by name and kind (`my-farms.csv`), never by address; the audit trail records counts only.

**Application farm link.** A program application may name one of the applicant's farms (`program_applications.farm_id`, an id, and `farm_verified_at_apply`). The farm's size and crops are copied into the application (existing fields); a reviewer of the same municipality gets a read-time summary (name, area, barangay, crops, verified now) and never the outline; the Platform Admin gets no summary. The id is kept when the application is kept (an anonymised account's applications stay, the farm itself is deleted with the account).

## 3. Municipality (tenant) data

| Collection | Personal data | Notes |
|---|---|---|
| `tenants` | municipality name, contact `name`/`email`/`phone`, `billing_email`, billing details (inline `Subscription`, never sent to staff) | contacts are staff, not members |
| `invoices` | billed party name and address, payer reference and note | "billing statements, not official receipts"; kept (financial) |
| `invite_jobs` | the e-mail, name and role of each person in a bulk invitation, outcome per row (never a link) | 30 days, TTL |
| `ai_settings` | provider key, sealed with `internal/secret` (only `keyLast4` is shown) | |

## 4. Records about what happened

| Collection | Personal data | Copies of identity | Retention |
|---|---|---|---|
| `audit_logs` | actor id, name, role, job title, `ip`, `user_agent`; target label (a name or e-mail); free-text note | names **as of the event**, on purpose | insert-only; `AUDIT_RETENTION_DAYS` TTL (0 = keep) |
| `ai_conversations`, `ai_messages` | what a person asked the assistant and the final answer | none | `AI_CONVERSATION_RETENTION_DAYS`, TTL; private to one person |
| `ai_actions` | a proposed price record waiting for confirmation | none | 10 minutes, then expires |
| `ai_usage` | token counts per person per day | none | TTL |
| `job_runs` | counts only | none | 90 days |
| `counters` | invoice-number counter | none | |
| online presence (memory of the API copy, and with Redis one key `agri:presence:<user id>`) | that a person's app is open right now (for the green dot other members see) | none | **never written to MongoDB**; the key expires after 70 s and is deleted when the last live stream of the person closes; no history, no "last seen"; nothing to export or anonymise |
| Field Report place search (text typed in the map's "Find a place" box; the browser calls Mapbox geocoding directly, only on submit) | a place name the farmer chooses to type | none | **never reaches our server or database**; Mapbox sees the text and the device address; results are shown, not stored |
| Field Report outline (the polygon a farmer draws; `POST /api/field-report/analyze`) | the field's corners (a location) | none | **processed, never stored**: read in memory to fetch satellite photos, never written to MongoDB, logs, audit entries, errors or metrics (tests pin the log and the refusals); the answer carries no coordinate; the imagery host receives only a bounding box from our server's address; nothing to export or anonymise. The base-map pictures are fetched by the farmer's browser from Mapbox (api.mapbox.com): Mapbox sees the device address and the viewed area, never the outline or the account (named in the privacy notice). Saving a field later is a new collection and a new row here |

## 5. What each right means here

- **Export (`GET /api/me/export`, any signed-in person, 5 an hour, audited `me.export`)**: a zip of CSVs built from an allow-list of columns per collection (`service/my_export.go`, `mySources`). It never includes the password hash, two-step material, token version or other people's addresses and notes (the delivery address and payment notes of an order are included only for the buyer). Who you follow or block is shown in the app, not in the zip. A new collection with personal data needs a source here.
- **Deletion (farmers, buyers, suppliers; `POST /api/me/delete-request`)**: confirmed with the password; refused while there are open orders. The account is deactivated at once (all sessions end) and a single-use link (`/cancel-deletion?token=`) is e-mailed. After 14 days the daily job `accounts.anonymize` runs `repository.AnonymizeRepository.Anonymize`:
  - **deleted**: posts, comments, follows, blocks, notifications, sessions, tokens, payment proofs and QR codes (private pictures), assistant conversations and usage, price follows, farm finance entries, crop listings, supply products;
  - **kept without the person**: orders (name replaced by "Deleted account", delivery address, contact message and payment proof removed, amounts and status stay), program applications (name, phone, RSBSA number and documents removed; the card file is deleted with the account's private files), chat messages the person sent (text, name and photo removed), conversation entries, reports, guides;
  - **the account row** stays as "Deleted account" with an unusable password and an `@deleted.invalid` address, so records still point at something; it can never be restored;
  - **not changed**: the audit trail (insert-only, names as of the event); beneficiary-list PDFs uploaded by a municipality (the municipality's record); other uploaded picture files (`/uploads/...`: profile photos, listing and post pictures) are unlinked from every record but the files remain in storage until the storage is purged.
  Staff, administrators and the Platform Admin cannot use the self-service route: their accounts are in municipal records and the security log, so an administrator decides.
- **Retention**: see the last column above and section 6.
- **Copies**: any new place that stores a person's name, phone, address or picture next to a record is a copy and must be listed in section 2 and handled by export and anonymization.

## 6. Retention and processing decisions

| Decision | Choice | Where |
|---|---|---|
| Beneficiary-list PDFs | encrypted at rest (AES-256-GCM, bound to municipality and file; older plain files are served until `secrets.reseal` seals them) | `service/program_list.go` |
| Account deletion | self-service, 14-day grace, cancel by e-mailed link | `service/account_deletion.go` |
| Privacy notice | accepted at sign-up and when accepting an invitation (version, time, address stored); a new version blocks the app until accepted | `internal/privacy`, `middleware.consentAllowed` |
| Chat messages | deleted after 2 years | daily job `retention.sweep` |
| Notifications | deleted after 90 days | daily job `retention.sweep` |
| Assistant conversations | `AI_CONVERSATION_RETENTION_DAYS`, a municipality may choose less | AI settings |
| Audit trail | `AUDIT_RETENTION_DAYS` (0 = keep) | audit repository |

The notice text is `backend/internal/privacy/notice.txt`. **It is a draft: counsel must review it and the operator's legal name and the Data Protection Officer's contact must be filled in before launch.**

## 7. Outside processors

| Processor | Data sent | Purpose |
|---|---|---|
| Brevo (e-mail) | recipient e-mail and first name, the message | invitations, reset links, account notices |
| Have I Been Pwned (Pwned Passwords) | first 5 characters of a SHA-1 of a candidate password, nothing else | refuse breached passwords |
| A municipality's chosen AI provider | the questions a signed-in person asks plus tool results in "minimal data" form (no names, e-mails or phones) | AgriBot, only when the municipality connects its own key |
| Browser push services (Google, Mozilla, Apple, Microsoft; only for people who turn notifications on) | the device address and one encrypted line that says only "You have a new message", "An order was updated" or "A payment needs your attention" (no names, text or amounts) | wake the phone for chat, order and payment events |
| Hosting / database / file storage | everything above, encrypted in transit | the service itself |
