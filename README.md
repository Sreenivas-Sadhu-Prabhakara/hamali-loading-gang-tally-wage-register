# Hamali Loading-Gang Tally & Wage Register

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/): open-source tools for micro and small businesses in India and the Philippines.

## What it does

Logs each loading or unloading job (work date, gang, truck, quantity in bags, quintals, tonnes or trucks, rate, the hamals who did it), shares each job's piece-rate wage among those hamals to the paisa, records advances, cash repayments, fines, damage and other deductions, and makes the gang wage sheet: gross per hamal, deductions within the legal limits with the rest of advances and other deductions carried forward (a fine is never carried), net pay, a check against the minimum daily wage you entered, and the Mathadi or hamali Board levy at the rate you entered for that Board. Posting a sheet freezes it in an append-only, SHA-256 hash-chained register, which exports to CSV.

## Who it's for

Transport godowns, mandis, APMC traders and warehouses that pay loading and unloading labour (hamal, mathadi or toli gangs) by the bag, tonne or truck.

## The rules it implements

| Rule | What the tool does | Source (checked) |
|---|---|---|
| Code on Wages, 2019, s. 18; Wages (Central) Rules, 2026, r. 13; Code on Wages (Maharashtra) Rules, 2026 — all deductions in a wage period, advances included, at most 50% of that period's wages; the excess carries forward | Applies the cap per wage sheet, rounded down to the paisa; carries the rest, still owed. A lower cap can be set as your own policy; a higher one is refused | https://www.taxmann.com/post/blog/wages-central-rules-2026-code-on-wages-chapter-wise-guide/ (22 Dec 2026, via the build's law check); https://elplaw.in/wp-content/uploads/2026/12/Maharashtra-Notifies-Labour-Code-Rules-2026-Key-Compliance-Updates-for-Employers.pdf |
| Code on Wages, 2019, s. 19(4): fines in a wage period at most 3% of that period's wages; s. 19(6): no fine is recovered in instalments or after 90 days from the day it was imposed | Applies the 3% first among deductions. A fine is taken once, by the first posted sheet that covers its date; the part above the limit is **not** carried, and a fine dated more than 90 days before the pay day is not taken. Read from a non-government copy of the Act: check current rules | https://www.advocatekhoj.com/library/bareacts/codeonwages/19.php (opened 29 Dec 2026) |
| Maharashtra Mathadi, Hamal and Other Manual Workers (Regulation of Employment and Welfare) Act, 1969, s. 3(2)(d-i) remitting wages to the Board and s. 3(2)(j) defraying the scheme's cost; each Board fixes its levy by notice | No levy rate is shipped. You enter each Board's rate with its date and source; a Board gang's sheet cannot be posted without one. Levy = Σ job amount × rate in force on the job's date, rounded half up once. **The levy base (gross wages) is this tool's assumption: check your Board's scheme** | Act text: https://www.icsf.net/wp-content/uploads/1969/06/273_maharashtra_mathadi_hamal_and_other_manual_workers_regulation_of_employment_and_welfare__act_1969.pdf (opened 29 Dec 2026) |
| Maharashtra Mathadi ... (Amendment) Bill, 2025 (L.C. Bill No. III of 2025): defines "manual work", raises the child-labour age in s. 16 from 14 to 18 | Not modelled. Whether it has been enacted was **not checked** | https://prsindia.org/files/bills_acts/bills_states/maharashtra/2025/LCBill3of2025MH.pdf (introduced 19 Mar 2025; opened 29 Dec 2026) |
| Code on Wages, 2019, ss. 5–9: State minimum wages; no national floor wage figure confirmed | No figure shipped. You enter the State's daily rate with its date and source; a sheet cannot be posted without one; each hamal's earnings per day, across all gangs, are checked against it and flagged, not blocked | https://prsindia.org/files/bills_acts/bills_parliament/2026/Wages_Rules_2026.pdf (22 Dec 2026 law check) |
| Wages register: Form IV under the Wages (Central) Rules, 2026 (Maharashtra uses the same numbers) | **The CSV and the printed sheet use this tool's own working layout, not the prescribed form.** The notice is written into the CSV and shown in the register tab | https://www.taxmann.com/post/blog/wages-central-rules-2026-code-on-wages-chapter-wise-guide/ |

The two shipped limits live in `internal/hamali/rules.go`, with their sources. Every figure you enter is recorded in the register itself, with its date and source; one without a source is shown as unverified on every sheet that uses it. Posting a sheet needs a ticked confirmation and a name, and the figures used are copied into the payment.

## Install and run

```sh
go build
./hamali-loading-gang-tally-wage-register -addr 127.0.0.1:8080 -data ./hamali-loading-gang-tally-wage-register-data.json
```

Open `http://127.0.0.1:8080`. Go 1.25 or later, standard library only. Tests: `go test ./...`.

## Data and privacy

Everything is one JSON file at the `-data` path, written with permissions 0600: only your user account (and an administrator of the machine) can read it. It holds hamals' names, Board numbers, wages and advances. The tool makes no outbound network connection. The CSV export's filename carries only the date. Back the file up yourself; an empty, cut-off or unreadable file is refused at start, never opened as a blank register.

## Scope and accuracy

- Nothing is edited or deleted. A correction is a new entry naming the one it replaces. A paid job cannot be changed: reverse the payment first (only the latest payment touching those hamals can be reversed). An advance or deduction a payment has counted cannot be voided; record a cash repayment or a new entry.
- A job is shared **equally** among the hamals ticked. A larger share for the gang leader is not modelled.
- One wage sheet is treated as one wage period for the 50% and 3% limits. A sheet runs from the gang's last paid day; unpaid jobs dated earlier are picked up and marked late.
- Deduction order (fines, damage or loss, other, advance recovery) is this tool's choice; the law sets the total, not the order.
- The minimum-wage check compares a day's piece-rate earnings with a daily rate. It does not know hours worked, so a flagged day may be a part day.
- It does not compute PF, ESI, overtime, gratuity, the Form I or Form IX registers, the Form V wage slip, or ESI Form 8B; it does not know which work a Board covers.
- The hash chain shows that the file was changed by hand after the fact. It cannot stop someone deleting the whole file, or re-sealing a forged chain from scratch.
