# Incident response

For a suspected security incident: stolen account or device, leaked key or password, data shown to the wrong people, a hacked server, a lost backup. **Write down times as you go** (when you learned, what you did, when). Fill in the contact lines before launch.

| Role | Person | Contact |
|---|---|---|
| Incident lead (decides, talks to the municipality) | _to fill in_ | _to fill in_ |
| Data Protection Officer | _to fill in_ | _to fill in_ |
| Technical operator (runs the commands below) | _to fill in_ | _to fill in_ |

## The first hour
1. **Stop the harm, keep the evidence.** Do not delete logs or records. Note the request id (`X-Request-ID`, also in error messages) of anything suspicious: the server log is masked (no e-mails, phone numbers or tokens) but request ids, routes and status codes are kept.
2. **Contain** with the smallest step that works:
   | Situation | Command or action |
   |---|---|
   | One account is taken over | `go run ./cmd/admin revoke-sessions -user <e-mail>`, then reset its password (member: "Forgot password"; Platform Admin: `reset-password` below). Access tokens already issued stop working within about 15 seconds (the per-request cache). |
   | A municipality's staff are affected | `revoke-sessions -tenant <tenant id>`; suspend the municipality in the Platform Admin screen if staff must stay out. |
   | Everything is suspect (server or secret leaked) | `revoke-sessions -all`, rotate the secrets below, restore from a clean backup if data was changed. |
   | The Platform Admin cannot sign in | `echo '<new long password>' \| go run ./cmd/admin reset-password -email <e-mail> -reset-mfa` (every use is audited). |
   | A member must be shut out now | Suspend or deactivate the account in the approvals screen (ends its sessions at once). |
3. **Rotate what leaked.** `JWT_SECRET`: set a new value and restart (signs everyone out). `AI_KEY_ENCRYPTION_KEY`: put the new key in `AI_KEY_ENCRYPTION_KEY`, the old one in `AI_KEY_ENCRYPTION_KEY_PREVIOUS`, restart, run `go run ./cmd/admin reencrypt` until all counts are 0, then remove the previous key. A municipality's AI provider key: the municipal admin removes it in Settings and the provider revokes it. Database password / `MONGO_URI`, `JOBS_SECRET`, mail and storage keys: change at the provider and in the service environment.
4. **Check the trail itself.** `go run ./cmd/admin verify-audit` — if a chain says `BROKEN`, someone changed the log outside the application: keep a copy of the database before anything else.
5. **Work out what was reached.** The audit trail (`/admin/audit`, export `GET /api/audit-logs/export`) shows privileged actions with the address and device; beneficiary-list opens are recorded as `program.list_view`; data exports as `me.export` / `tenant.export`; sign-ins and refresh-token reuse as `auth.*`. Compare with `DATA_INVENTORY.md` to see which personal data the affected collections hold.

## Telling people (Philippine Data Privacy Act)
- If personal data may have been acquired by an unauthorized person and there is a real risk of serious harm, the National Privacy Commission and the affected people must be notified **within 72 hours of knowing** (NPC Circular 16-03). The DPO decides and files; **counsel confirms the current rules** (this paragraph is guidance, not legal advice).
- The notice to people says in plain words what happened, what data, what we did, what they can do (change password, watch for messages), and who to ask.
- Tell each affected municipality's administrator first; they are the people's first contact.
- Keep a record of every incident, including those not reported, with the reasoning.

## After
Restore normal service (see `RESTORE_TEST.md` if data must come back), write down what happened and the fix, add a test or a check where possible, and update this file and `DATA_INVENTORY.md` if you learned something.
