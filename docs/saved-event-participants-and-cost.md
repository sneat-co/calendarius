# Add participants and an expected cost to a saved event

## Card and access

`event_create` saves the event first. Its ChatGPT card can then offer **Add participants** and **Expected cost**. Skipping, closing, expiring, or failing the card leaves the original event saved. Ask only for missing selections, amount, or currency. The user confirms the complete change on the card.

Bind the authenticated card to the original create proof, including creator, exact Family Space, event, and original schedule. A replay may show the saved-event result. Show enrichment on replay only when the original schedule can be proven from that create action. Current record data alone cannot establish that baseline. For new writes require the current creator, active Space membership, explicit Calendar edit and general write access. Admit only an active, ordinary user-created event with a bounded schedule unchanged since create. Exclude managed events, bookings, source-linked tasks, and adjusted occurrences. A fresh confirmation after expiry still uses the original schedule baseline.

## Optional fields

- **Participants.** With Contacts read access, load the keyed, active-only Contactus directory. Offer active people with the directory’s `IsSpaceMember` role. For linked accounts, also require current Space membership. A family contact may qualify without a linked account. Return display names and contact IDs only in app-only metadata. At save, validate distinct reviewed selections and recheck each selected contact against the same rules using current authoritative records. Reuse the Calendarius Contactus relationship path to add the `participant` role only. Preserve every existing link, including hidden ones. Prohibit principal assignments, other role grants, and invitations.
- **Expected cost.** Offer a first estimate for one unadjusted, dated non-recurring occurrence. Require a positive integer in minor units within the existing fact limits and projector currency support (EUR, GBP, USD). Use `TermUnitSingle`, length `1`, `ExpenseQuantity: 1`, and price ID `single1`. A current option or prior price revision blocks a new estimate. The amount is the expected total for that occurrence. It has no payer or beneficiary and moves no money. [Paymentus ownership](https://github.com/sneat-co/paymentus/blob/main/spec/features/wallet-money-movements/README.md#scope-of-ownership)

## Review, save, and recovery

Bind a ten-minute confirmation to the account, Space, event, original create proof, request ID, reviewed event version and price revision, exact prior state, and normalized selections and amount. Compare the prior state directly or by server fingerprint because legacy edits can leave the version unchanged.

In one Calendarius transaction, check current Calendar edit, general write, and Space access on every attempt. Also recheck Contacts read for any participant-bearing submit or replay. Then check `receipts4spaceus` against the request and verify its result event ID. A match confirms the original operation even after expiry or when new writes are ineligible. Return separately authorized current state only. On a miss, require an unexpired confirmation and re-read all eligibility inputs before any writes, including creator, event state and schedule, prior state, price revision, and selected members. Recheck the current clock after those reads, immediately before the first write. Apply the requested links and first price together with existing price history and the receipt in that transaction. The receipt result contains only the event ID.

A different payload with the same request ID conflicts. Stale state or a competing write requires reload and fresh review. After an uncertain response, reload through the keyed result and receipt before retrying the exact request. Expiry ends writes from that confirmation.

## Preview and verification

Build the keyed preview for the original creator with current Calendar read access and Contacts read for a participant-bearing confirmation. Require the exact signed estimate request, its matching applied receipt, the unchanged original schedule, and the same amount and currency at the first price revision. A reschedule or later price revision withholds the preview. Build one complete commitment fact from the stored local start date. The host passes only that event's fact to Budgetus `ProjectFinancialCommitmentsWithProvenance`. Display the event-specific estimate only for one complete result with provenance matching the exact event, occurrence, price, and local date. The app response exposes only the authorized event summary, eligible picker entries, and projected amount, currency, and date. Keep `ContactLinks`, hidden IDs, and raw records private. Model output contains no person details. Monthly access requires a separate permission decision. Display uses keyed reads, with no `WHERE`, per-person reads, writes, or tracking.

Verify create and save replay, revoked access, hidden links, forged selections, concurrent edits, atomicity, expiry, unadjusted local-date projection, and display read and write counts with synthetic fixtures. Reuse current storage layouts.
