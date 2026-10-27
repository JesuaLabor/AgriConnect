# Subsidy Beneficiary List (PDF) — Implementation Plan (for review)

Status: **implemented (not committed); see section 11 for deviations from this plan.** Date: 2026-10-28. Scope: backend (Go) + web app. The mobile PWA has no programs screen today, so it is out of scope.

---

## 1. What changes

LGU staff can post a **beneficiary-list program**: instead of a form farmers must fill in, they attach a PDF of the farmers who get the subsidy. Farmers of that town open the PDF in the app and look for their name. Programs that still need an application (trainings and similar) keep today's flow unchanged.

Your answers shape the design:
- **Every farmer in the town sees the whole list** → one shared PDF per program, no per-farmer filtering.
- **The list probably has barangay and RSBSA number** → no matching logic is needed now; those columns just help farmers find themselves.
- **Trainings still need applications** → two program types, not a replacement.

| In scope | Out of scope (later) |
|---|---|
| Program type: *beneficiary list* vs *application required* | Importing the list as structured data (CSV/Excel) and showing "you are on the list" per farmer |
| Staff upload, replace and remove one PDF per program | Per-farmer claim/distribution tracking |
| Farmers of the program's town (and LGU/Super Admin) view and download it | Mobile PWA / APK programs screen |
| Notify farmers when a list is posted or updated | Keeping every old file version (history lives in the audit trail) |
| Audit-trail events for upload, replace, remove | |

---

## 2. Decisions (defaults I will use unless you change them)

| # | Question | Default | Why |
|---|---|---|---|
| D1 | Where is the PDF stored? | **MongoDB GridFS** (inside your existing Atlas database) | The list contains names, so it should not sit on a public CDN. GridFS lets the backend check who may download before sending any bytes, needs no new service or keys, and avoids Cloudinary's PDF delivery restrictions on free plans (I believe they apply, but have not tested it). Cost: counts against Atlas's 512 MB free storage, which is plenty for a few dozen lists. |
| D2 | Max file size | PDF only; limit set by env `PROGRAM_LIST_MAX_MB`, **default 10**, can be raised to **50** | A text list of thousands of names is well under 1 MB; scans are the main way to exceed it. 50 MB is technically fine (see section 8 for the storage, download and upload trade-offs) |
| D3 | Who can open the list | Logged-in, approved **farmers whose municipality matches the program**; LGU staff in the program's jurisdiction; Super Admin. For a region-wide program: any approved farmer or LGU staff in that region. Buyers and suppliers: no | Matches "every farmer in the town sees the whole list" |
| D4 | Notify farmers when a list is posted or replaced | **Yes**, one in-app notification per approved farmer in the program's area | The point of the feature is that farmers find out without asking |
| D5 | History of replaced files | **None** — the old file is deleted; the audit trail records who replaced it and when | Keeps storage small and limits how long wrong names stay stored |
| D6 | Can staff remove a list? | **Yes** (deletes the file bytes, logged) | Needed if a list with wrong or sensitive names is uploaded by mistake |
| D7 | Deadline for list programs | Not shown or required | Not meaningful for a list |
| D8 | Data-minimisation notice | Staff see a one-line warning in the upload form: the list is visible to all registered farmers of the town; keep to name, barangay and (optionally) RSBSA number; leave out phone, address and other IDs | Names plus government IDs are personal data under the Data Privacy Act |
| D9 | Structured list import / "you are on the list" badge | **Later (phase 2)** | Needs RSBSA on the farmer profile, which today only exists inside applications |

---

## 3. What exists today (findings that affect the work)

- Programs live in `government_programs`; the model is `backend/internal/models/program.go`. `GET /api/programs` and `GET /api/programs/{id}` are **public**, so nothing sensitive may be added to the program JSON.
- The upload endpoint (`/api/upload`) only accepts images and videos and sends them to Cloudinary/R2/local disk. It is not reused here, because those targets are public.
- Farmer page: `web/src/pages/GovernmentProgramsPage.tsx` (2,052 lines). It maps backend programs into a `UnifiedProgram`, shows hard-coded **sample programs** when the backend returns none, and has an `isOutOfJurisdiction` check and an Apply flow. A deadline in the past puts a program into "Past / Closed".
- Staff page: `web/src/pages/ManageGovernmentProgramsPage.tsx` (1,812 lines). The create form is at `handleCreateProgram`, and every program card shows Applications / Pending / Approved counters.
- `ContactLguModal` already exists and can be reused for "my name is missing or misspelled".
- `inJurisdiction()` (added with the audit trail) already decides whether LGU staff may act on a program; this feature reuses it.
- The Mongo driver in use (v2.8.0) includes `GridFSBucket`, so no new dependency.
- The farmer's RSBSA number is **not** on the user profile (only on each application), which is why D9 is deferred.

---

## 4. Backend design

### 4.1 Data model (`models/program.go`)

```go
type ProgramType string
const (
    ProgramTypeApplication     ProgramType = "application"      // default; documents without a type count as this
    ProgramTypeBeneficiaryList ProgramType = "beneficiary_list"
)

// Added to Program:
Type     ProgramType  `bson:"type,omitempty"      json:"type"`            // "" is read as "application"
ListFile *ProgramList `bson:"list_file,omitempty" json:"list,omitempty"`

type ProgramList struct {
    FileID     bson.ObjectID `bson:"file_id"     json:"-"`                // never sent to clients
    FileName   string        `bson:"file_name"   json:"fileName"`
    Size       int64         `bson:"size"        json:"size"`
    Version    int           `bson:"version"     json:"version"`
    UploadedAt time.Time     `bson:"uploaded_at" json:"uploadedAt"`
    UploadedBy bson.ObjectID `bson:"uploaded_by" json:"-"`
}
```
The public program JSON therefore shows only "a list exists, called X, updated on Y"; never the file ID or the uploader.

`CreateProgramRequest` gets an optional `type` field. Unknown values are rejected. Existing programs keep working because an empty type means "application".

### 4.2 Endpoints (`router.go`, inside the existing authenticated `/api/programs` group)

| Method + path | Who | What |
|---|---|---|
| `PUT /api/programs/{id}/list` | LGU staff (own jurisdiction), Super Admin | Multipart upload (`file`). Replaces the current list. Returns the updated program |
| `GET /api/programs/{id}/list` | farmers, LGU staff, Super Admin per D3 | Streams the PDF. Headers: `Content-Type: application/pdf`, `Content-Disposition: inline; filename=...`, `Cache-Control: private, no-store`, `X-Content-Type-Options: nosniff` |
| `DELETE /api/programs/{id}/list` | same as upload | Deletes the file and clears the list metadata |

Registered next to the existing routes, so they get `JWTAuth` and (for upload/remove) `RequireRole(lgu_staff, super_admin)`. Authorization beyond role (jurisdiction, farmer's town) is checked in the service.

### 4.3 Service logic (`ProgramService`, new methods)

**Upload / replace**
1. Load the program; it must be of type `beneficiary_list` (otherwise error).
2. LGU staff: `inJurisdiction(actor, program)`; otherwise the "unauthorized to ..." error (maps to 403) and a `denied` audit entry.
3. Limit the body with `http.MaxBytesReader` (`PROGRAM_LIST_MAX_MB` + slack). Read the first 512 bytes: it must be a PDF (`http.DetectContentType` returns `application/pdf` for `%PDF-`). Reject anything else, including a `.pdf` extension on other content.
4. Stream into GridFS with a sanitised display name (strip path, limit length). Then set `list_file` (version = old + 1) on the program; **only after** that succeeds delete the old GridFS file, so a failed upload never leaves the program without a list.
5. Audit: `program.list_upload` (first time) or `program.list_replace`, with `changes: {"list": [oldName, newName]}` and the program's jurisdiction.
6. Notify (D4) — asynchronous, see 4.5.

**Download**
1. Load the program. If it has no list: 404.
2. Allowed if: Super Admin; LGU staff in the program's municipality (or in the region, for a region-wide program); an approved farmer whose municipality equals the program's (or whose region matches, for a region-wide program). Everyone else: 403. Out-of-town farmers get a clear message, not the file.
3. Stream from GridFS.

**Remove**: same authorization as upload; delete the GridFS file, clear `list_file`, audit `program.list_remove`.

### 4.4 Guards on the existing application flow
- `SubmitApplication` rejects a `beneficiary_list` program ("this program does not take applications").
- `CreateProgram`: for `beneficiary_list`, no deadline default, and eligibility/required documents are optional.

### 4.5 Notifications
- On upload and replace, notify every **approved farmer** in the program's area (same town, or region for region-wide programs): "New subsidy list posted: {title}. Check if your name is on the list." (or "…list updated"), linking to `/programs`.
- Add `NotificationRepository.CreateMany` (one `InsertMany`) and run it in a goroutine with a detached context so the staff member's request does not wait.
- `shortcut:` no queue or retry. A town with thousands of farmers inserts in one batch; if the process dies mid-way, some farmers miss the notification (the list itself is still visible).

### 4.6 Audit trail integration
New action keys: `program.list_upload`, `program.list_replace`, `program.list_remove`. Add them to the web page's action labels; the existing "Programs" filter (`program.*`) already covers them. Viewing the list is **not** logged (volume and farmer privacy).

### 4.7 Files

| File | Change |
|---|---|
| `models/program.go`, `models/audit.go` | fields and constants above |
| `repository/program_repository.go` | GridFS bucket (`db.GridFSBucket()`), `SetList`, `ClearList`, `UploadFile`, `OpenFile`, `DeleteFile` |
| `repository/notification_repository.go` | `CreateMany` |
| `service/program_service.go` | upload, download, remove, type guards, notifications |
| `handler/program_handler.go` | three new handlers |
| `router/router.go` | three routes |

---

## 5. Web design

### 5.1 Staff — Manage Programs (`ManageGovernmentProgramsPage.tsx`)
- **Create form:** a two-option switch at the top, "Beneficiary list (subsidy)" or "Application required (training, etc.)". For *beneficiary list* the form shows the title, description, agency, an image (as today) and a **PDF drop area** (accept `application/pdf`, size limit from the server config, shows file name and size, Remove button). Eligibility, required documents and deadline are hidden. The D8 notice appears under the drop area. Submit requires a file.
- **Submit sequence:** create the program, then upload the PDF. If the upload fails, the program still exists with "No list attached yet" and a retry button; the error is shown in a toast.
- **Program card (list type):** the Applications / Pending / Approved counters are replaced by "📄 {fileName} · {size} · updated {date} · v{n}", with buttons **View list**, **Replace list** and **Remove list** (confirmation dialog). The applications panel and its per-program application fetch are skipped for this type.
- **Types and API:** extend `GovernmentProgram` and `CreateProgramPayload`; add `programApi.uploadList`, `programApi.downloadList` (returns a Blob) and `programApi.removeList`. Invalidate the program cache after changes.

### 5.2 Farmer — Government Programs (`GovernmentProgramsPage.tsx`)
- **Card:** a "SUBSIDY LIST" badge, and the button reads **View beneficiary list** instead of "Apply Now →". The "Past / Closed" category ignores the deadline for this type.
- **Detail modal:** no eligibility, documents or Apply. It shows "Last updated {date}", the PDF in an embedded viewer (about 70 vh), plus **Open in new tab** and **Download**. Text: "Look for your name. If it is missing or misspelled, contact your LGU", with a button that opens the existing `ContactLguModal`.
- **Out-of-town farmers:** the existing jurisdiction message is shown and the file is never requested (the server would answer 403 anyway).
- **Why a Blob:** the PDF endpoint needs the login token, so the page fetches it with the API client, makes an object URL and hands that to the viewer. Phones often show only the first page in an embedded viewer, which is why "Open in new tab" and "Download" are always present.
- **Staff tip shown in the upload form:** upload a *text* PDF (exported from Excel/Word), not a scan, so farmers can use their viewer's search box.

### 5.3 Everywhere else
- Sidebar and routes: unchanged (same pages).
- Audit Trail page: three new action labels.

---

## 6. Testing plan

**Go tests** (Mongo-backed, same helpers as the audit tests; no SKIP allowed):
1. Upload a valid PDF → stored, metadata set, version 1, one `program.list_upload` entry. Upload again → version 2, old file gone, `program.list_replace`.
2. Rejections: a text file named `.pdf`, a file over the configured limit, an empty file, upload to an application-type program.
3. Staff of another town: refused (403 message) and a `denied` audit entry; the list is unchanged.
4. Download: farmer of the town gets identical bytes; farmer of another town 403; buyer/supplier 403; staff of the town and Super Admin OK; no program list → 404; region-wide program allows farmers of the region.
5. Remove: bytes deleted, metadata cleared, `program.list_remove`.
6. `SubmitApplication` on a list program is rejected; on an application program it still works.
7. Notifications: farmers of the town (approved only) get one; farmers of other towns, pending farmers and staff do not.
8. Public program JSON never contains the file ID or uploader.
9. Router: `PUT/GET/DELETE /api/programs/{id}/list` return 401 without a token.

**Smoke script:** add `GET /api/programs/<any id>/list` without a token → 401.

**Web:** `tsc -b`, `oxlint` (counts must not rise), production build.

**Manual QA matrix** (each as the right role, at desktop and phone width, light and dark): staff creates a list program → farmer of the town sees the notification and the PDF; farmer of another town cannot; staff replaces the list → "updated" date and notification; staff removes it → farmers see "list not available"; a training program still has the Apply flow; Android WebView/PWA: download link works.

---

## 7. Work breakdown (each step leaves the build green)

| # | Task | Est. |
|---|---|---|
| 1 | Model changes, GridFS repository methods, upload/download/remove service + handlers + routes, type guards | 1 d |
| 2 | Notifications (`CreateMany`), audit events, application guard | 0.5 d |
| 3 | Go tests (section 6) + smoke script | 0.75 d |
| 4 | Web staff UI: create form, drop area, card, replace/remove | 1 d |
| 5 | Web farmer UI: card, detail modal with viewer, contact LGU | 1 d |
| 6 | Docs (`CLAUDE.md`, skill), QA pass, fix-ups | 0.5 d |
| **Total** | | **~4.75 days** |

Commit plan: (a) backend, (b) tests/smoke, (c) staff UI, (d) farmer UI, (e) docs. I will not commit unless you ask.

---

## 8. Risks and limits

- **Privacy:** the whole list is visible to every approved farmer of the town (your decision). Access is login-gated and checked on the server, but anyone with access can save or screenshot it. The D8 notice and the "name, barangay, optional RSBSA" guidance reduce what is exposed; deciding what the LGU may share is their policy call.
- **Not a searchable list:** farmers scan or search a PDF by eye. Scanned (image-only) PDFs cannot be searched. Phase 2 (structured import) fixes this and enables "you are on the list" per farmer.
- **Free-tier storage:** files live in your Atlas free cluster (512 MB shared with everything else). At 10 MB this is fine for dozens of programs. At 50 MB, ten lists would fill the entire cluster, including the user data. If 50 MB files become routine, move list storage to a private Cloudflare R2 bucket (signed download links) instead of Atlas.
- **Big files are slow for farmers:** the viewer must download the whole PDF first, which is painful on rural mobile data. Staff should compress scans or export a text PDF.
- **Big uploads on Render free:** a 50 MB upload from a phone can be slow and can fail if the connection drops; the upload is all-or-nothing and the old list stays in place until the new one is saved. I have not checked Render's request-size limits.
- **Backups:** Atlas M0 has no automatic backups; a lost database loses the PDFs. Staff keep the originals.
- **Render free plan:** large downloads go through the API server, which sleeps when idle (first open may take about 50 seconds).
- **Mobile:** viewing in the Android WebView needs a download/open-externally action; not covered because the mobile app has no programs screen yet.
- **Existing sample programs** in the farmer page stay as they are (they are demo data with no type, so they behave as application programs).
- **Left alone on purpose:** `ReviewApplication` and `CreatePriceRecord` still have no jurisdiction check (reported with the audit trail work).

## 9. Definition of done

- A staff member can create a list program with a PDF, replace it and remove it; each action appears in the Audit Trail.
- Approved farmers of the town can open and download the PDF and get a notification; nobody else can fetch the file (verified by tests and a live check).
- Training/application programs behave exactly as before.
- The program JSON served publicly exposes no file ID or uploader.
- `go vet`, `go test` (with Mongo, no SKIP), `tsc`, `oxlint` (no new warnings), production build and the smoke script pass.

## 10. What I need from you

Reply **"approved"** to use the defaults in section 2, or say which of D1–D9 to change. The most important ones to confirm are **D1 (store PDFs in your database instead of Cloudinary)** and **D8 (what staff may put in the list)**.

---

## 11. Implementation notes (deviations from the plan above)

- **Size limit:** `PROGRAM_LIST_MAX_MB`, default **10**, accepted range 1-100 (out-of-range values fall back to 10). You agreed with the 10 MB default; raise it in the environment if staff need more.
- **Notifications are synchronous, not a goroutine** (section 4.5 said asynchronous). One batch insert in the request keeps behaviour and tests deterministic; it is fine for thousands of farmers. The code carries a `shortcut:` comment.
- **The upload really streams:** the handler reads the multipart body with `MultipartReader` and pipes the PDF into GridFS; it is never buffered whole in memory.
- **Oversize behaviour:** a file slightly above the limit gets a clean `413 "file is too large (max N MB)"`. A file far above it (more than ~1 MB over) makes the server drop the connection while the browser is still sending, so the browser sees a network error instead of the 413; the web app then shows an "upload was interrupted, the PDF may be too large" message.
- **A non-staff user uploading a large file** gets the same dropped-connection behaviour when refused by the role check before the body is read; no UI offers this to them.
- **Region-wide and nationwide programs:** farmers/staff of the region can view the list of a region-wide program; a program with no region at all is visible to every approved farmer. Town staff cannot change a region-wide program's list (only Super Admin).
- **`createdBy` on the public program JSON is unchanged** (it was already public); only the list's file ID and uploader are hidden.
- **Not built (as planned):** structured list import and "you are on the list" matching; the mobile app has no programs screen.
- **Verified in a real browser** (headless Chrome against a local build): staff create form, upload, replace button and cards; farmer list view and PDF viewer in light and dark themes and at phone width; locked card for another town; audit-trail labels.
