# Ingestion

Getting a Household's real-world transactions into the Ledger: from statement files and bank feeds, through categorisation, to being Matched or Accepted.

## Language

**Connection**:
A link between an Account and an outside source of its transactions, named uniquely within its Account. It is either a statement file import (the main kind) or a live bank feed.
_Avoid_: Integration, sync, link, feed

**Statement import**:
One upload of a bank statement file through a Connection, which produces Imported transactions.
_Avoid_: Upload, file sync

**Export balance**:
The bank's booked balance, excluding card authorisations not yet booked, when a statement file was exported. Every Statement import carries one. The first import works out the Account's Opening balance from it, and every later import is checked against it (ADR-0018). When the Connection's mapping reads a balance column, every Export balance must also equal the file's balance.
_Avoid_: Current balance, available balance, closing balance

**Balance check**:
The test that an Account's Opening balance plus all its non-Discarded Imported transactions equals a Statement import's Export balance. A failed check refuses the import. When the import produced Suspected duplicates, the check waits until they are decided. A file's rows booked in a closed month are ignored, so a row missing from a closed month shows up as a failed check (ADR-0024).
_Avoid_: Reconciliation, validation

**File's balance**:
The balance on a statement file's newest row, read from its mapping's balance column. The newest row is told by the balances alone: the rows are oldest first when the last row's balance is the first row's plus every later row's amount, and newest first the other way round. Every readable row counts, including rows the import ignores. Through such a mapping, an Export balance that isn't the file's balance, or a file whose balance can't be worked out, refuses the import.
_Avoid_: Closing balance, statement balance

**Void**:
Withdrawing the latest Statement import of an Account, while none of its rows are Accepted and none fall in a closed month, so a corrected file can be uploaded. Its Imported transactions become Discarded.
_Avoid_: Delete, undo, rollback

**Imported transaction**:
A transaction brought in through a Connection, as opposed to one a User entered by hand.
_Avoid_: Bank transaction, synced transaction

**Bank names**:
The names a bank puts on a statement row, kept on its Imported transaction exactly as the file gave them, trimmed: the payer (who paid), the payee (who was paid) and the merchant (the shop a card payment was made at). Each is optional, in any combination.
_Avoid_: Raw names, counterparties

**Party**:
The person or business on the other side of an Imported transaction, derived from its Bank names: the merchant, then the payee for money out (zero included) or the payer for money in, then the other of the two. It is what the Ledger Transaction gets on Accept.
_Avoid_: Payee (except for the bank's column), counterparty, merchant (except for the bank's column)

**Pending**:
The state of an Imported transaction waiting for a User to Accept or Discard it. A Suspected duplicate becomes pending when it is kept, and an Accepted one returns to pending when its Transaction is reversed. A pending row booked in a month that is Not open yet waits, untouchable, until that month opens.
_Avoid_: Unreviewed, new, open, unconfirmed

**Accepted**:
The state of an Imported transaction that a User has confirmed as new because no manual entry corresponds to it, and whose Category the User has confirmed. The system offers Category suggestions but never Accepts on its own; with no Category, the transaction goes to Uncategorised. The row records its Category source, and keeps its current Category up to date as the Transaction is recategorised. Two rows on two of the Household's statement Accounts can be Accepted together as the two legs of one Transfer, which have no Category and no Category source.
_Avoid_: Approved, cleared

**Rule**:
A Household's named instruction for suggesting a Category for Imported transactions, such as "Party contains MERCADONA → Groceries". It is enabled or disabled, and its conditions, all of which must hold, are on the Party, the description, the Account and the direction (money in, or money out for zero too); text compares with equals, contains or starts with, ignoring case and accents, and at least one condition is on text. A Rule whose Category doesn't fit a row's direction (an Expense Category on money in, an Income one on money out) is skipped for that row. Rules have no order: when several enabled Rules match a pending row, each Category they give is a Category suggestion, and two or more is a Conflict. A matching Rule hides learned and similar suggestions. A Rule never Accepts a row; it can recategorise Accepted Transactions only through a Rule application. Any member manages Rules, and deleting or disabling one changes no Transaction.
_Avoid_: Filter, automation, mapping

**Category suggestion**:
A Category offered for a pending Imported transaction, worked out when the row is read and never stored. Each comes from one source, tried in order, each only when the ones before found nothing: the enabled Rules that match it; else **learned**, the current Category of the Household's latest Accepted row with the same normalised Party and direction (for a row with no Party, the same description with its digits removed); else **similar**, up to three Categories of Accepted rows whose Party (or description) is close by trigram similarity. Transfer legs and Uncategorised rows teach nothing.
_Avoid_: Prediction, auto-category, guess

**Conflict**:
Two or more Category suggestions from Rules for one pending row: Rules that disagree on its Category. The User picks one; no Rule wins on its own. Rules agreeing on a Category give one suggestion naming all of them, which is not a Conflict. Not to be confused with a Suspected duplicate.
_Avoid_: Clash, tie, overlap (for an apply, see Rule application)

**Category source**:
Where the Category of a Transaction Accepted from an Imported transaction came from, kept on the Imported transaction (ADR-0027): **Rule**, naming the Rules whose suggestion was chosen or that applied it; **Learned**, a learned or similar suggestion chosen at Accept; **Manual**, any other Category chosen at Accept, or any later recategorisation by a User. A row in Uncategorised, and a Transfer leg, has none. A Rule application never overwrites a Manual Category. Reversal clears it with the Category.
_Avoid_: Origin, provenance, reason

**Rule application**:
One retroactive apply of a Rule to the Household's Accepted Imported transactions that aren't Transfer legs and whose Category source isn't Manual: every one the Rule matches and fits whose Category differs, closed months included. It happens on a change to the Rule's conditions or Category, and, when the member chooses, on creating or enabling it, after a preview of exactly what it will change; a stale preview refuses it. It records each row's previous Category and source, so it can be undone once, at any time, even after the Rule changed or was deleted. Undo restores only the rows still as it left them, and skips the rest, saying why: changed since, reversed since, or a previous Uncategorised in a month since closed. An apply that would change nothing records no Rule application.
_Avoid_: Run, batch, bulk edit

**Suspected duplicate**:
An Imported transaction that looks like one already imported for the same Account, but not certainly. It waits until a Household member decides whether to keep it as a real transaction or Discard it, which can be decided even in a month that is Not open yet. When the bank's own transaction ID proves a repeat, it is skipped at import and never becomes a Suspected duplicate. A Match links two records of one money movement from different sources; a Suspected duplicate is the same source repeating itself.
_Avoid_: Duplicate, conflict, possible match

**Discarded**:
The state of an Imported transaction that must never reach the Ledger: a Suspected duplicate confirmed as a repeat, a pending row a Household member rejected, or a row of a voided Statement import. It does not block a Month close and does not count in a Balance check.
_Avoid_: Deleted, ignored, rejected
