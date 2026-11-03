# Backup and restore: what was tested

Scripts: `scripts/backup.sh` (encrypted dump) and `scripts/restore.sh`. A backup you have never restored is a hope, not a backup: **repeat this test after changing the scripts, and once a quarter on the real database** (restore into a scratch database with `--into`, never over live data).

## What the test did (2026-11-03, throwaway MongoDB 7)
1. Built a source database with two users, a crop listing and a GridFS pair (`program_lists.files` / `.chunks`).
2. `MONGO_URI=... BACKUP_PASSPHRASE=... DB_NAME=restore_src scripts/backup.sh out/` made one file, mode 600. Searching the file for the e-mail addresses and the database name found nothing (encrypted).
3. Restoring with a wrong passphrase failed with "could not decrypt the backup" and restored nothing (exit 1).
4. `scripts/restore.sh <file> --into restore_dst` restored every collection: users 2/2, listings 1/1, GridFS files 1/1, chunks 1/1. (The test data had no custom indexes, so index recreation was not exercised: after a real restore the API recreates its indexes at start-up.)
5. Restoring a second time without `--drop` left the existing data as it was (users stayed at 2, not 4).
6. `BACKUP_KEEP=1` removed older backups.

The tools were run from a MongoDB container through a small wrapper script (`MONGODUMP_BIN`, `MONGORESTORE_BIN`) because the host has no MongoDB Database Tools.

## What is NOT in the backup, and must be kept separately
| Secret | Why |
|---|---|
| `AI_KEY_ENCRYPTION_KEY` (and `_PREVIOUS` during a rotation) | Beneficiary lists, two-step sign-in secrets and municipalities' AI keys are stored encrypted with it. **Without this key the restored copies of those are unreadable and cannot be recovered.** Keep a copy in a password manager or a sealed envelope held by two people, not next to the backups. |
| `BACKUP_PASSPHRASE` | Without it the backup file cannot be opened. Keep it apart from the files. |
| `JWT_SECRET`, `JOBS_SECRET`, provider keys | Environment variables of the service, not in the database. A new `JWT_SECRET` simply signs everyone out. |

## Restore procedure (real incident)
1. Stop the API (or put it in maintenance) so nothing writes while you restore.
2. Restore into a **scratch** database first: `scripts/restore.sh <file> --into agriconnect_check`. Look at the counts (`users`, `tenants`, `audit_logs`, `program_lists.files`).
3. Start the API against the scratch database with the saved `AI_KEY_ENCRYPTION_KEY`; sign in as a Platform Admin and open a beneficiary list and a municipality's AI settings. If the list opens, the key is right.
4. Only then restore over the live database: `scripts/restore.sh <file> --drop`, restart the API, and check `/api/health`.
5. Records written after the backup are lost (the audit trail shows the time of the last entry). Tell the affected municipalities.
6. After restoring, run `go run ./cmd/admin revoke-sessions -all` if the incident was a security one (see `INCIDENT_RESPONSE.md`).

## Schedule (the operator's job)
Daily `scripts/backup.sh` from the host or a scheduled job, copy the file to storage in a different place from the database, 14 copies kept (`BACKUP_KEEP`). The hosting provider's own snapshots are an extra layer, not a replacement: they cannot be restored into a scratch database for a test.
