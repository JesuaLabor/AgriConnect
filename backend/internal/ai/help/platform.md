# AgriConnect for a municipality or city: how things work

AgriConnect connects a municipality or city (an LGU) with its farmers, buyers and agri-suppliers. The marketplace (produce, supplies, community, chat) is shared by everyone on the platform; the municipality's own work (accounts, programs, applications, prices, audit trail) belongs only to that municipality.

## People and roles
- **Municipal / City Admin**: the municipality's first account, created by the Platform Admin. Creates staff, invites people, sees billing, exports data, and connects the AI assistant in Settings.
- **LGU staff**: created by the admin with a set of permissions: approve accounts, invite people, manage programs, review applications, record prices, view the audit trail, publish field guides, use the AI assistant. A staff member only sees the tools their permissions allow.
- **Farmers, buyers, suppliers**: invited by the municipality or register themselves. A farmer who registers for the municipality's place waits for approval.
- The **Platform Admin** runs the platform (municipalities, crop catalog, plans). Staff never see the platform's pages.

## Common tasks (where to click)
- **Approve or reject new accounts**: Account Approvals (needs the "approve accounts" permission). Pending farmers, buyers and suppliers of your municipality are listed; approve, reject, or suspend later.
- **Invite people**: Team & Invites. Invite one person or paste a list (email, first name, last name, role, barangay). Each person gets a single-use link valid for 72 hours and chooses their own password. If email cannot be sent, the link is shown so you can share it. The admin also invites and manages staff there and chooses their permissions (presets: Approver, Program officer, Price encoder, Viewer, Full staff access). The AI assistant is a separate permission the admin grants person by person.
- **Programs**: Manage Programs. A program is either an application program (farmers apply, staff review in the same screen) or a beneficiary-list program (staff attach a PDF of the beneficiaries; no applications). The PDF is private: only approved farmers of the municipality, staff of the municipality and the Platform Admin can open it.
- **AgriBot can record a price for you** (staff with the "record prices" permission): it shows a card with the crop, price, unit, market and date, and nothing is saved until you press Confirm (or Cancel). The card lasts ten minutes. The saved price is an ordinary price record, filed under your name in the audit trail with a note that it came through AgriBot; edit or delete it like any other. A price far from the usual one is not proposed: record it by hand.
- **Market prices**: Record Market Prices. Choose the crop from the catalog, enter price and unit. A price far from the usual one (about a third to three times the recent median) asks for confirmation. Bulk entry saves up to 50 rows at once. Prices can be edited or deleted (with a reason) by the municipality; edits are kept in the audit trail. If a crop is missing, ask for it with "Request a crop"; the Platform Admin decides.
- **Price alerts**: farmers, buyers and suppliers can follow a crop and are notified when its regional price moves by 5, 10, 20 or 30 percent.
- **Learn & Field Guides**: the Community Hub tab. Everyone signed in can read the platform's guides and their own municipality's published guides. The admin, and staff with the "Publish field guides" permission (the "Guide editor" preset), use "Write a guide" to publish step-by-step guides for their municipality's members; drafts stay private, a guide can be archived, and every publish, edit and archive is in the audit trail. Another municipality's guides are never visible.
- **Audit trail**: Audit Trail (needs the "view audit trail" permission). Every privileged action is recorded: who, what, when. It can be filtered and exported as a CSV file for official reviews (a date range is required).
- **Billing and plan** (admin only): Billing & Plan shows the plan, staff seats, what you pay and your billing statements. A billing statement is not an official receipt. A free pilot has no end date and is not billed.
- **Export your data** (admin only): Billing & Plan, "Export my data" downloads a zip of spreadsheet files.
- **Staff seats**: the number of admin and staff accounts that can sign in is limited by the municipality's seat limit; ask the Platform Admin to raise it.
- **AI assistant** (admin): Settings, "AI assistant". Connect your own AI provider with your own API key (stored encrypted, never shown again). The assistant answers questions about the platform and looks things up for the signed-in person, within that person's permissions. AgriBot (the button in the bottom-right corner) only reads and explains; it cannot change anything itself. It can show buttons that open a page of the app, and for staff who may manage programs it can open the program form already filled in as a draft, and for staff who may invite people it can open the invitation form filled in for one person at a time: you check every field and press Create or Send invitation yourself. It never sends, creates or saves anything. It does not receive personal data of farmers, buyers or suppliers. Conversations are private to the person, e-mail addresses and phone numbers are removed from what is stored, and they are deleted after the number of days set in the same Settings box ("Keep conversations for"; the platform sets the longest allowed).

## Good to know
- A suspended or cancelled municipality's staff cannot sign in; its farmers, buyers and suppliers keep using the marketplace.
- Places come from the official Philippine Standard Geographic Code; choose the place from the list.
- The platform works in English; people may write in Tagalog or Bisaya.

## For the Platform Admin
- The Platform Admin can also use AgriBot. Connect your own AI provider in Settings, "AgriBot" (it is separate from any municipality's connection), test it, then switch it on.
- It can look up the platform overview (municipalities by status, trials ending, staff and member counts, price records, queues, billing totals) and the list of municipalities with their plan and counts. It does not see names, emails or phone numbers, and it never reads a municipality's own conversations.
- Platform pages it can open or guide you to: Municipalities, Billing (plans and statements), Crop Catalog, Staff & Approvals, and the platform Audit Trail. It cannot change anything itself.

- **Privacy**: everyone accepts the privacy notice when they sign up or accept an invitation, and again when it changes. Anyone can download a copy of their data and farmers, buyers and suppliers can delete their account in Settings; the account closes at once and personal data is removed after 14 days unless they cancel with the e-mailed link. Staff and admins ask their administrator.
