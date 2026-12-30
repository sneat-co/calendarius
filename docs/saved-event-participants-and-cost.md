# Add participants and an expected cost to a saved event

## Card and access

`event_create` saves the event first. Its ChatGPT card can then offer **Add participants** and **Expected cost**. Skipping, closing, expiring, or failing the card leaves the original event saved. Ask only for missing selections, amount, or currency. The user confirms the complete change on the card.

Use authenticated, keyed access bound to the creating user, exact Family Space, and event returned by create. Require the current creator, active Space membership, explicit Calendar edit and general write access. Route saves through the authenticated Sneat endpoint. Admit only an active, ordinary user-created event with a bounded schedule unchanged since create. Refuse managed events, bookings, source-linked tasks, and adjusted occurrences. Recheck access and eligibility on load, submit, and replay.

## Optional fields

- **Participants.** With Contacts read access, load the keyed, active-only Contactus directory. Filter to people satisfying `IsSpaceMember` and return only display names and contact IDs in app-only metadata. Accept selected IDs from the reviewed picker only. On save, verify each selected contact is still active and a member in that Space. Reuse the Calendarius Contactus relationship path to add the `participant` role only. Keep all existing links, including hidden ones. Use contact links exclusively and prohibit principal assignments, role grants beyond `participant`, and invitations.
- **Expected cost.** Offer a first price only for one dated non-recurring occurrence with a valid local start date. Require a positive integer in minor units within the existing commitment fact range and a currency supported by the projector (EUR, GBP, USD). Use existing `TermUnitSingle`, length `1`, `ExpenseQuantity: 1`, and the `single1` price ID. A current option or prior price revision blocks the first-price write. The estimate has no payer or beneficiary and moves no money. [Paymentus ownership](https://github.com/sneat-co/paymentus/blob/main/spec/features/wallet-money-movements/README.md#scope-of-ownership)

## Review, save, and recovery

Bind a ten-minute confirmation to the account, Space, event, request ID, reviewed event version and price revision, exact prior state, and normalized selections and amount. Compare the prior state directly or by server fingerprint as ordinary legacy edits may leave the event version unchanged. The Calendarius transaction rechecks authority, creator, event status, schedule, and selected membership on every attempt. Read before writes. Apply the requested links and first price together through the existing workers, with existing price history and a `receipts4spaceus` receipt in that transaction. Store only the matching result event ID in the receipt result.

The receipt binds one request ID to one reviewed payload. A matching receipt confirms the original operation only after current authorization and result checks. Return current state separately from that confirmation. A changed payload, stale snapshot, or competing submission that changed the event requires reload and fresh review. After a timeout, reload the keyed event and check the same receipt before offering retry with the exact request. Expiry ends writes from that confirmation. Reopening requires current state and a fresh confirmation.

## Preview and verification

Read one keyed Calendarius commitment fact with one occurrence on the stored local start date. Reuse Budgetus `ProjectFinancialCommitmentsWithProvenance` to display an event-specific **Expected cost** when projection succeeds. A monthly budget view requires a separate permission decision. Display uses keyed reads, with no `WHERE`, per-person reads, writes, or tracking. A missing or ambiguous projection leaves the confirmed event and its saved details available. Existing event, link, price history, and receipt layouts suffice.

Verify permission changes, hidden links, forged selections, stale and competing submissions, atomicity, lost responses and expiry, existing prices, recurring exclusions, local-date projection, and display read and write counts with synthetic fixtures.
