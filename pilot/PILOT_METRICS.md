# What to measure in the pilot, and where each number comes from

Checked against the code on 2026-11-11 (screen paths from the code, not clicked through: confirm each one once with a real municipal admin login before relying on it; in particular the LGU Monitoring page `/lgu/dashboard` is in the Platform Admin's menu and is a permission-checked route, so check that your municipal admin can open it). **Readable today** = a screen or export gives it with no new code. **Gap** = not available; the smallest addition is named so you can decide (nothing was built for these).

## Readable today

| Number for the regional report | Where to read it | Who can |
|---|---|---|
| Members signed up and approved, by role (farmers, buyers, suppliers) | Platform overview: `GET /api/platform/overview` → `people.members`; the Platform Admin's dashboard tiles | Platform Admin |
| New members in the last 30 days | same → `people.newMembers30d` | Platform Admin |
| **Weekly active members** (approved farmers, buyers, suppliers who signed in in the last 7 days; a number only) | same → `people.activeMembers7d`; shown under the Members tile ("signed in this week"). The overview is cached for 60 s. | Platform Admin |
| Staff who used the system in the last 30 days | same → `people.activeStaff30d` (staff only, not farmers) | Platform Admin |
| **Marketplace activity, last 30 days, whole platform** (crop listings posted, crop orders, supply orders, chat messages: numbers only) | same → `market.listings30d`, `cropOrders30d`, `supplyOrders30d`, `messages30d`; the "Marketplace (30 days)" tile (orders, with listings and messages in the hint) | Platform Admin |
| Registered farmers of the municipality | LGU Monitoring (`/lgu/dashboard`) → total registered farmers | Municipal admin / staff |
| Crop orders: count and value | LGU Monitoring → total transactions count and value, monthly trends | Municipal admin / staff |
| Most-listed crops | LGU Monitoring → top crops | Municipal admin / staff |
| **Farm funnel per municipality**: farms waiting, verified, sent back (drafts are never counted: they are private to the farmer); program applications and how many carry a farm; median hours from sending a farm to the team's decision (farms decided in the last 30 days; a verification later withdrawn counts with the withdrawal time) | Platform Admin: `GET /api/platform/overview` → `adoption[].farms` (`submitted`, `verified`, `sentBack`, `applications`, `applicationsWithFarm`, `decided30d`, `medianDecisionHours`), the "Farms and applications by municipality" table on the dashboard (cached 60 s). Municipality: `GET /api/lgu/farms/stats` → `funnel`, the box on top of the Waiting tab of Verify farm locations (`/lgu/farms`). Counts only: no farm name, person or place. | Platform Admin / municipal admin and staff with `farms.verify` |
| Government programs and applications by status | LGU Monitoring → applications by status; `programs.csv` and `applications.csv` in the tenant export | Municipal admin |
| Market prices recorded by the Office (and per day) | `prices.csv` in the tenant export; overview → `prices.perDay`, `prices.total30d`, per municipality `prices7d` | Municipal admin / Platform Admin |
| Community activity: posts and comments | LGU Monitoring → community activity | Municipal admin / staff |
| What the Office's staff did (approvals, programs, prices) with times | Audit Trail (`/lgu/audit`); CSV from `GET /api/audit-logs/export` (a date range, up to 366 days); `audit.csv` in the tenant export | Municipal admin (permission `audit.view`) |
| A copy of all the municipality's governance data at the end | `GET /api/tenant/export` (zip: users, programs, applications, prices, audit, subscription, invoices) | Municipal admin |
| Feedback scores and quotes | `FEEDBACK_FORM.md`, tallied by hand | you |
| Support questions | a simple tally sheet kept by the person answering Help & Support messages | you |
| Time saved on approvals and price recording | `FEEDBACK_FORM.md` section B, plus the audit trail timestamps for how many were done | you + Office |
| **How often the chat limits fire** (a member sending more than 30 messages a minute, or starting more than 20 new conversations a day) | `GET /api/internal/metrics` with the `METRICS_TOKEN` → `agriconnect_chat_limited_total{kind="messages_per_minute"}` and `{kind="new_conversations"}`. It counts refused requests, not people (one person retrying counts many times), since the API last started and per API copy: add the numbers of every copy, and note that it restarts at 0 on each deploy, so write the number down at the weekly check-in and subtract last week's. No names or ids. If it is more than a handful a week, the numbers need a second look before anyone changes them. | you (operator) |

## Gaps (decide before the pilot starts if you want them in the report)

| Wanted number | Why it is missing | Smallest addition |
|---|---|---|
| **Listings and orders per municipality** | The marketplace is platform-wide: the platform counts below cover everyone, and the municipality's export has no marketplace data | Count them per municipality through the sellers' municipality (a join), or run a read-only count in the database by hand each week; build it only if the pilot needs it |
| **Price page views** | Not tracked on purpose (the app does no view tracking) | Not recommended; use "prices recorded" and the feedback question instead |
| **Per-municipality adoption over time** | The overview shows today's state, not a history | Save the overview numbers once a week (copy them into a sheet; or add a weekly snapshot job) |

## Suggested weekly sheet (copy into a spreadsheet)
Date · members approved (farmers / buyers / suppliers) · new members 30d · pending approvals · orders count and value · listings (by hand) · prices recorded 7d · programs open · applications received · posts · support questions · feedback forms collected.

## Honest limits for the report
- A pilot of one municipality shows adoption and usefulness, not statistical proof; say so.
- Numbers come from the pilot database only; do not mix in demo or load-test data (`@demo.test`, `@loadtest.invalid` accounts).
- The privacy notice is still a draft until the legal review is done; do not share member-level data outside the municipality.
