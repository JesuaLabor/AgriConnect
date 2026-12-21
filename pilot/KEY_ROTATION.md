# Rotating the leaked AI_KEY_ENCRYPTION_KEY (plan A1)

Who does this: the project owner. Time: about 30 minutes, plus the checks.

## Why
Commit `cc538d56` once put a real `AI_KEY_ENCRYPTION_KEY` in `backend/.env.example`. The file is clean now. The git history is not. Anyone who has the history has that key.

This key encrypts three things in the database:
1. Two-step sign-in (TOTP) secrets.
2. Each municipality's AI provider key.
3. Beneficiary-list PDFs.

Do this for every environment that ever ran with the leaked value (your own machine, a test host, staging, production). If an environment never used it, write "never used" in `SECURITY_SETUP.md` section 0 for that environment and skip it.

## How the key ring works (checked in `backend/internal/secret/secret.go`)
- There are two variables: `AI_KEY_ENCRYPTION_KEY` (the current key) and `AI_KEY_ENCRYPTION_KEY_PREVIOUS` (one old key).
- A key is 32 random bytes written as base64. That is 44 characters ending in `=`. Nothing else is accepted. No commas, no lists.
- The current key seals new data. Both keys can open old data.
- **The ring holds only ONE previous key.** If you rotate twice without finishing, data sealed with the oldest key becomes unreadable.
- The API refuses to start without `AI_KEY_ENCRYPTION_KEY`.

## What `go run ./cmd/admin reencrypt` does (checked in `backend/cmd/admin/main.go`)
- It connects to the database named by `MONGO_URI` and `DB_NAME` in your shell. It is not an API call.
- It re-seals every record that is not on the current key: two-step secrets, AI keys, beneficiary lists.
- It prints one line: `re-encrypted with the current key: N two-step secrets, N AI keys, N beneficiary lists`.
- The numbers are how many it changed in this run. A second run should print `0 two-step secrets, 0 AI keys, 0 beneficiary lists`.
- A record whose key is not in the ring is skipped silently. It is not counted. See the warning in step 6.
- It is safe to run twice. Each change is a conditional update.
- The daily jobs `secrets.reseal` and `ai.rotate_keys` do the same work every day. Running the command by hand just does it now.

## Before you start
1. Be able to edit the API's environment variables (Render dashboard) and restart it.
2. Install Go and `openssl` on your computer. Open a terminal in the project.
3. Allow your computer's IP address in the MongoDB Atlas network access list. Remove it again at the end (step 9).
4. Take a fresh backup first: `scripts/backup.sh` (see the header of that file for the variables it needs). Keep it. It is your safety net.

## Steps

### 1. Make the new key
```bash
openssl rand -base64 32
```
Copy the output. Put it in your password manager now, under the name "AgriConnect AI_KEY_ENCRYPTION_KEY (new)". Do not paste it into chat, an issue or a screenshot.

### 2. Keep the old key
Copy the current value of `AI_KEY_ENCRYPTION_KEY` from the host. Save it in the password manager as "(old, delete after rotation)". You need it in the next step.

### 3. Deploy with both keys
On the API host, set:
- `AI_KEY_ENCRYPTION_KEY` = the NEW key.
- `AI_KEY_ENCRYPTION_KEY_PREVIOUS` = the OLD key.

Restart the API. The API now seals new data with the new key and still opens old data with the old one.

Check:
```bash
curl -s https://<api host>/healthz
```
It must print `ok`. If the API did not start, the log names the variable. Usual cause: a pasted space, a missing `=`, or a key that is not 44 characters.

Do not run `reencrypt` before this deploy is healthy.

### 4. Run `reencrypt`
Use the same keys as the host. Type secrets without echo so they stay out of your shell history. Run all of this in ONE terminal window.
```bash
cd "/home/jesua/Documents/My Personal Project/AgriConnect/backend"
read -rs MONGO_URI;                     export MONGO_URI
read -rs AI_KEY_ENCRYPTION_KEY;         export AI_KEY_ENCRYPTION_KEY
read -rs AI_KEY_ENCRYPTION_KEY_PREVIOUS; export AI_KEY_ENCRYPTION_KEY_PREVIOUS
export DB_NAME=agriconnect_staging
go run ./cmd/admin reencrypt
```
Each `read -rs` waits for you to paste a value and press Enter. Nothing shows on screen. Order: the Mongo connection string, then the NEW key, then the OLD key.

`DB_NAME` is `agriconnect_staging` for staging (see `render.staging.yaml`). Use the database name of the environment you are rotating. The default is `agriconnect`.

Note: the command also loads `backend/.env` if it exists. Variables already set in your shell win, so the lines above are safe.

Expected: one `re-encrypted with the current key: ...` line. Write the numbers down.

### 5. Run it again
```bash
go run ./cmd/admin reencrypt
```
Expected: `0 two-step secrets, 0 AI keys, 0 beneficiary lists`.

### 6. Check nothing is stuck before you remove the old key
A zero does not prove everything moved. It also shows zero when a record's key is missing from the ring. So also do the check list below WITH the old key still in place. If a check fails now, the old key is still there to help.

Warning: if the first run printed numbers lower than you expected (for example 0 AI keys when a municipality has the assistant on), stop. Check that `AI_KEY_ENCRYPTION_KEY_PREVIOUS` really is the key that was in use before. Wrong order of the two keys gives a quiet 0.

### 7. Check list (all must pass, with both keys set)
1. Two-step sign-in works. Sign in as the Platform Admin and as a Municipal/City Admin. The 6-digit code step must accept your code.
2. AgriBot answers. In a municipality that has the assistant on, ask it a question ("how many open programs do we have?"). It must answer. If it fails and the municipality's key worked before, that key was probably not re-sealed: see Problems below.
3. A beneficiary PDF opens. As a staff member or approved farmer of that town, open a program of type "beneficiary list" and open its list. The PDF must show. (Each open is audited as `program.list_view`. That is normal.)
4. Audit chain is fine: `go run ./cmd/admin verify-audit` prints `ok` lines and exits 0. (Same shell as step 4.)

### 8. Remove the old key
1. On the API host, delete `AI_KEY_ENCRYPTION_KEY_PREVIOUS` (or set it empty). Keep `AI_KEY_ENCRYPTION_KEY` as the new key.
2. Restart the API. `/healthz` must say `ok`.
3. Repeat the check list (step 7, items 1 to 3) once more. This proves the system works with the new key alone.
4. In the password manager, delete the "(old)" entry. Keep it only if old backups must be restored (see "Old backups" below).

### 9. Clean up
1. Close the terminal window (this drops the exported variables). Or run `unset MONGO_URI AI_KEY_ENCRYPTION_KEY AI_KEY_ENCRYPTION_KEY_PREVIOUS DB_NAME`.
2. Remove your computer from the Atlas network access list.
3. Update your local `backend/.env` if it used the leaked key. `backend/.env` is ignored by git. Use a fresh key from `openssl rand -base64 32`, not the production one.

### 10. Store the new key apart from the backups
1. Keep a copy of the new key in a password manager, or a sealed envelope held by two people.
2. Do NOT keep it in the same place as the database backups (`RESTORE_TEST.md` explains why: backups without the key cannot be read, and backups with the key are readable by whoever steals them).
3. Write the date of rotation in `SECURITY_SETUP.md` section 0.

## Rollback
Before step 4 nothing was re-sealed. To go back: set `AI_KEY_ENCRYPTION_KEY` to the old key, delete `AI_KEY_ENCRYPTION_KEY_PREVIOUS`, restart.

After step 4 some records are sealed with the new key. To go back, swap the two values: `AI_KEY_ENCRYPTION_KEY` = old, `AI_KEY_ENCRYPTION_KEY_PREVIOUS` = new, restart. Both keys can open everything. Do not delete either key until the cause is fixed. You can run `reencrypt` again afterwards to move records back to whichever key is current.

After step 8 (old key removed) there is no going back by configuration. Restore from the backup of "Before you start" step 4 only if data cannot be opened, using the old key (`RESTORE_TEST.md`).

## Problems
- **API will not start after step 3.** Read the log line. Fix the variable (44 characters, ends with `=`). Or roll back as above.
- **A municipality's AI says it has no key.** `reencrypt` skipped it because its old key was not in the ring. Ask the Municipal/City Admin to enter the provider key again in Settings. It is a stored provider key, not your master key.
- **A beneficiary list does not open.** Same cause. Staff upload that list again.
- **A person cannot pass the two-step code.** Their secret was skipped (its key was not in the ring). For the Platform Admin: `echo '<new long password>' | go run ./cmd/admin reset-password -email <address> -reset-mfa` (every use is audited). For other people, the way to clear their two-step sign-in was not checked for this guide: they can use their recovery codes, or you must look it up in the app before the pilot (see open questions in the hand-off).

## Old backups
Backups taken before this rotation hold data sealed with the leaked key. Anyone with the leaked key and such a backup can read it. Decide for each old backup: delete it, or keep it and treat it as sensitive. If you ever restore one, set the old key as `AI_KEY_ENCRYPTION_KEY_PREVIOUS` and run `reencrypt` again.

## Related
- `LAUNCH_CHECKLIST.md` section 1 and `SECURITY_SETUP.md` section 0 (the short version).
- `INCIDENT_RESPONSE.md` step 3 (the same rotation in an emergency).
- `RESTORE_TEST.md` (backups and where the key lives).
