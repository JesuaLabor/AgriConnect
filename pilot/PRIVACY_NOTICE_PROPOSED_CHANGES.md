# AgriConnect: proposed changes to the privacy notice (for counsel's review)

*Companion to `PRIVACY_REVIEW_BRIEF.md`. These are proposals only: `backend/internal/privacy/notice.txt` is NOT changed. Text in [square brackets] is a decision or a fact only the owner or counsel can supply. After counsel agrees, engineering edits `notice.txt` once, raises `privacy.Version` (every member then accepts the new text), and updates `DATA_INVENTORY.md` where a practice changes.*

## 1. Maps: say that every map in the app uses Mapbox
**Now:** the Mapbox paragraph begins "If you use the Field Report, the map you draw on is a satellite picture from Mapbox ...".
**Proposed (replace the first sentence; keep the rest about search text):**
> Wherever the app shows a satellite map (the Field Report, "My Farms" and the Android app), the map pictures come from Mapbox: your browser or phone asks Mapbox for the pictures of the area you look at, so Mapbox sees your device's address and that area, but not your name or account.

**Why:** the My Farms map and the phone app's map load Mapbox pictures from the person's device in the same way. **Decision:** none; factual.

## 2. Hosting, e-mail and error reports: name them
**Now:** "The service is hosted on cloud infrastructure. E-mail is sent through Brevo."
**Proposed:**
> The service and its database run on [hosting provider] in [country or region]. Uploaded files are stored [in the same place / with provider]. E-mail is sent through Brevo [location]. If error reporting is switched on, a short technical record of a failure (with names, e-mails, phone numbers and tokens removed) is sent to [Sentry, location].

**Decision (owner):** the provider, the regions, and whether error reporting will be on during the pilot. **Decision (counsel):** whether the notice must also say these transfers happen outside the Philippines.

## 3. Who is responsible, and the Data Protection Officer
**Now:** a placeholder sentence.
**Proposed structure (counsel to settle the roles):**
> [Name of the LGU] decides what personal data is collected for its programs and why. [Operator's legal name], [address], runs the AgriConnect service for it. Questions or requests about your data: [DPO name], [e-mail], [phone]. You may also contact the LGU at [LGU contact].

**Decision (counsel):** controller and processor, or joint controllers; who is the DPO. **Decision (owner):** the operator's legal name and address.

## 4. Records kept longer, and the legal reason
**Now:** "Orders and billing records and the audit trail are kept longer because the law and basic fairness between the two sides of an order require it".
**Proposed (neutral, with the periods filled in):**
> Orders, billing records and the audit trail are kept for [period] so that both sides of an order and your municipality can check what happened. If you delete your account, your name is removed from them.

**Why:** the engineers cannot confirm that a specific law requires these periods, and no automatic deletion exists for them today. **Decision (counsel):** the period and the basis. If a period is set, engineering adds a deletion job.

## 5. Evidence documents and verified farms: how long
**Now:** the Marked farms paragraph says files are kept and removed when the farm or account is deleted.
**Proposed (add one sentence, pick one option):**
> [Option A: Files stay until you remove them or delete the farm or account.] / [Option B: Files are deleted automatically [N months] after the farm is verified or sent back.] / [Option C: Files are deleted automatically [N months] after the farm is verified; the farm's outline and verification stay.]

**Decision (owner and counsel):** which option. Options B and C need a new daily clean-up job.

## 6. Breach notice
**Now:** "We will tell you and the National Privacy Commission without undue delay".
**Proposed:**
> We will tell the National Privacy Commission and the people affected within [the period the Commission requires] after we know that a security incident puts personal data at risk.

**Decision (counsel):** the period and who is told. It should also match `INCIDENT_RESPONSE.md`.

## 7. Staff of a municipality
**Not in the notice today.**
**Proposed (new short paragraph):**
> If you are on a municipality's team: what you do for your municipality (approving accounts, deciding programs and farms, recording prices) is saved in an audit trail with your name and, if set, your job title, and the municipality's administrator and the platform operator can read it. It is not changed or deleted.

**Why:** staff are also data subjects, and the audit trail is permanent. **Decision (counsel):** whether staff need a separate notice or an employment-side policy instead.

## 8. Not proposed, asked in the brief
- Whether land documents or RSBSA numbers need extra consent wording (sensitive information).
- Whether a stated lawful basis other than consent should appear for the LGU's own functions.
- Whether the notice should be available in Tagalog or Cebuano/Bisaya. The farmer guide already is in Tagalog; the notice is English only.

## 9. After sign-off
1. Edit `backend/internal/privacy/notice.txt` with the agreed wording.
2. Raise `Version` in `backend/internal/privacy/privacy.go` (the privacy test checks the notice describes marked farms and their files).
3. Update `DATA_INVENTORY.md` for any retention rule, and add a clean-up job and a test for each automatic deletion.
4. Run the backend tests and the consent e2e specs; every member then sees the consent page once.
