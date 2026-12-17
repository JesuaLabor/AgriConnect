# AgriConnect: brief for the privacy notice review

*For the lawyer or data protection adviser who reviews the notice before the pilot. Prepared by the engineering side from the code and `DATA_INVENTORY.md`. It states facts about the system and lists questions. It gives no legal conclusions.*

**Please review:** `backend/internal/privacy/notice.txt` (version 6, marked DRAFT). It is the text every member must accept at sign-up or invitation, and again whenever the version changes.

## 1. What the service is
A web app and phone apps where farmers, buyers and suppliers trade, and where a municipality or city (the "LGU") runs programs, prices and records for its own residents. Each LGU is a separate tenant. The pilot is planned for one municipality (the owner is approaching Malaybalay, Bukidnon; not yet confirmed), about 1,000 users. A member's data is visible to their own LGU's team according to permissions; the platform operator can see account records to run the service.

**Roles as the notice states them:** the LGU decides what is collected for its programs; the operator runs the service for it. There is no written agreement between the operator and the LGU yet.

## 2. Personal data held
| Group | Examples | Notes |
|---|---|---|
| Account | name, e-mail, mobile number, address, barangay, photo, password hash | mobile stored in E.164 |
| Payment details (optional) | GCash, Maya, bank account numbers, QR codes, proof-of-payment pictures | private files, shown only to the other side of an order |
| Program applications | RSBSA number (if given), farm size, crops | RSBSA is a government registry number |
| Marked farms (new) | farm name, outline (corner coordinates), area, barangay, crops, consent time | visible to the owner and the LGU team with a specific permission; never to other members, other LGUs or the platform admin |
| Farm evidence (new) | up to 5 photos or PDFs per farm, for example a title or tax declaration | stored encrypted; may contain ownership details and ID-like data |
| Activity | listings, orders, chat, posts, finance notes, farm calendar, AgriBot questions | chat 2 years, notifications 90 days |
| Security | sign-in devices and addresses, last sign-in, audit trail of staff actions | audit trail is hash-chained and insert-only |
| Notification address | the browser's push address | removed on sign-out or turning notifications off |

Member data export (`GET /api/me/export`) and deletion (14-day grace, then anonymisation) exist and are tested. Orders and applications stay without the person's name; the audit trail is not changed.

## 3. Who else receives data
| Recipient | What they receive | Location (to confirm) |
|---|---|---|
| Hosting, database and file storage | everything, encrypted in transit | **owner to fill in: provider and region** |
| Brevo (e-mail) | recipient e-mail, first name, the message | owner to confirm |
| Mapbox (satellite map) | the device's address and the area viewed, from the farmer's own browser or phone; typed place searches | United States |
| Element 84 Earth Search and Sentinel-2 | a rectangle around a field, from our server, for the Field Report only; never name or account | United States |
| Google, Mozilla, Apple, Microsoft push services | a generic line such as "You have a new message."; no names or amounts | various |
| AI provider chosen by an LGU (optional) | assistant questions without name, e-mail or phone | the LGU's choice |
| Pwned Passwords | the first five characters of a password hash | United States |
| Error monitoring (Sentry), only if enabled | scrubbed error data | not decided |

## 4. Differences between the notice and the system that the engineers noticed
1. **Mapbox is described only under the Field Report.** The "My Farms" map (and the Android app's farm map) also loads Mapbox pictures from the person's device. The notice should say so.
2. **Hosting provider, region and Sentry are not named** in the notice. The notice says "cloud infrastructure".
3. **The operator's legal name, address and the Data Protection Officer's contact** are still placeholders in the first paragraph.
4. **The notice says the operator keeps orders, billing records and the audit trail "because the law and basic fairness require it."** Please confirm the legal basis and the periods; the system has no automatic deletion for them.
5. **Evidence documents** are kept until the farm or the account is deleted. No separate retention period has been decided.
6. **Breach wording** is "without undue delay"; please confirm whether the notice should state the National Privacy Commission's timeframe.
7. The notice is written once for all roles; staff and administrators of the LGU are not told separately what is recorded about their own actions.

## 5. Questions for counsel
**Roles and agreements**
- Is the LGU the personal information controller and the operator its processor, or are they joint controllers? What written agreement is needed, and should it be signed before the pilot?
- Does a municipal ordinance or memorandum need to authorise the LGU to collect farm outlines and run the verification?

**Lawful basis and consent**
- Consent is taken as a tick on sign-up, and again before a farm is sent. Is that enough for farm outlines and evidence documents, or is another basis needed for the LGU's own public function?
- Do land titles, tax declarations or RSBSA numbers count as sensitive personal information under the Data Privacy Act? If so, what extra safeguards or consent wording are required?
- Are minors or members under 18 possible users, and if so what is required?

**Cross-border transfer**
- Do the transfers to Mapbox, Earth Search, Brevo, the host and push services need disclosure beyond what the notice says, or any contract terms?

**Retention**
- How long may evidence documents, verified farms, applications, orders and the audit trail be kept? What should the retention period for evidence be after a farm is verified?

**Registration and governance**
- Must the data processing system be registered with the National Privacy Commission, and by whom?
- Who is the Data Protection Officer for the pilot (the operator, the LGU, or both)? Please advise on a privacy impact assessment, and on a breach-response procedure that matches `INCIDENT_RESPONSE.md`.

**Rights**
- Is a 14-day deletion grace period acceptable? Is it acceptable that anonymised orders and applications remain?
- Is the in-app export (CSV files in a zip) a sufficient answer to an access request?

## 6. Where to look
- Notice text: `backend/internal/privacy/notice.txt`; version number: `backend/internal/privacy/privacy.go`.
- Every personal data field and who can read it: `DATA_INVENTORY.md`.
- Who can see what, by role: `AUTHZ_MATRIX.md`.
- Security evidence and open items: `SECURITY_STATUS.md` (section 8 lists items that only the owner can do).
- Incident procedure: `INCIDENT_RESPONSE.md`.

## 7. What happens after review
Engineering updates `notice.txt`, bumps the version (every member sees the new text and must accept it), updates `DATA_INVENTORY.md` if a practice changes, and adds any retention rule the counsel sets. Nothing in the pilot should start with real farmer data before this is done.
