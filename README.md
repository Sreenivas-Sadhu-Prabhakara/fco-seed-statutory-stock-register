# FCO & Seed Statutory Stock Register

A batch-and-expiry stock register for fertilizer and seed dealers in India. Every bag and packet in and out is booked against its lot, tied to the O-form or principal certificate it was bought under, and checked against the date on its tag. The register prints in the columns a paper stock book uses, ready for an inspector.

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)**: free, open-source tools for micro and small businesses in India and the Philippines.

Explainer and worked example: <https://sreenivas-sadhu-prabhakara.github.io/fco-seed-statutory-stock-register/>

## What it does

- **Keeps the book by lot.** A receipt opens a lot: the batch or lot number on the bag or tag, the source certificate it came under, the manufacture date, the seed's date of test and its "valid up to" date. Every later movement goes against a lot. There are eight movement types: receipt, sales return, excess on verification, sale, return to supplier, transfer out, damaged or written off, and shortage on verification.
- **Keeps the book balanced.** A lot can never go below zero at any point in the book. That includes back-dated entries, so a late-entered sale cannot use up stock that a later sale already took. A line whose removal would break a later balance cannot be removed.
- **Refuses to sell expired stock.** A lot can be sold up to and including its last valid day, but not after it. It can still be returned to the supplier or written off, which is how expired stock should leave the book. If you change a lot's expiry so that a sale already in the book becomes a sale of expired stock, the change is refused.
- **Sells first-expiry-first.** If a sale names no lot, it takes stock from the lots in order of expiry and splits across several lots when it has to. Every line keeps the same memo number and purchaser. The interface shows which lots a sale will take before you book it.
- **Prints the register.** One page per product, for any period, with a line for the balance brought forward. Each entry shows date, particulars, lot and validity, source certificate, who it came from or went to (with village), invoice or memo number and date, opening, received, total, issued, closing, the lot's own balance, rate, amount, remarks, and blank signature and inspector columns. You can download the same page as CSV.
- **Prints the stock and price board.** Shows saleable stock and the selling rate for each product on any day, with expired stock listed separately as not for sale.
- **Monthly abstract.** For each product in a month: opening, received, returns in, sold, other issues and closing, plus the sales value.
- **Physical verification.** Type in the count for each lot. The tool compares it with the book and, if you confirm, books every difference as an excess or a shortage on that day. Either all the adjustments are booked or none are.
- **Inspection check.** Lists what an inspector could find against the book on a given day:
  - **Objections:** expired stock still on hand, a receipt with no source certificate, a receipt dated outside its certificate's validity or not named on the certificate, a lapsed dealer licence.
  - **Warnings:** lots or licences close to expiry, certificates not entered on the licence, receipts without an invoice number, sales without a memo number or purchaser, and stock with no selling rate.

## Who it's for

Fertilizer dealers registered under the Fertilizer (Control) Order, and seed dealers licensed under the Seeds (Control) Order. Also for shops that hold both licences and keep both registers: each product belongs to one register, and every page, board and abstract can be filtered to one or the other.

## The named rules it implements

| Instrument | What this tool does with it |
| --- | --- |
| Essential Commodities Act, 1955 | The Act under which both control orders below are issued. The tool cites it for context only. |
| Fertilizer (Control) Order, 1985 | Keeps a fertilizer stock register by product and batch. Records the certificate of source (known in the trade as the O-form) each lot was bought under, whether that certificate is entered on your registration, and its validity. Flags any receipt that falls outside it. Prints a stock and price board. |
| Seeds Act, 1966, and Seeds Rules, 1968 | Records the lot number, class, date of test and "valid up to" date from each seed tag. Refuses any sale after that date. |
| Seeds (Control) Order, 1983 | Keeps a seed stock register by variety and lot. Records the principal certificate each lot came under. Prints a stock and price board. |

The tool cites no clause, rule or form numbers. The columns of a stock register and the format of a monthly return are set out in the orders and in what your state agriculture department prescribes, and they differ in detail. **Check current rules** with your agriculture office. If your office wants a different column order, the CSV export has every field.

The tool's own conventions, not rules, all changeable under *Dealer & data*:

| Figure | Default | Basis |
| --- | --- | --- |
| Lot expiry warning | 30 days ahead | This tool's convention |
| Licence and certificate expiry warning | 30 days ahead | This tool's convention |
| Seed validity | **none assumed**: you type the date printed on the tag | The validity period is set by the rules and may change; check current rules |

## Install and run

You need Go 1.25 or later. It uses only the standard library.

```sh
go build -o fco-seed-statutory-stock-register .
./fco-seed-statutory-stock-register

# or straight from the source directory
go run .

# a different port or data file
./fco-seed-statutory-stock-register -addr 127.0.0.1:8132 -data ~/stock-register.json
```

Then open <http://127.0.0.1:8080/>.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8080` | Address to listen on. Loopback only, so nothing on your network can reach it. |
| `-data` | `./fco-seed-statutory-stock-register-data.json` | Path to the local data file. |

Tests: `go test ./...` (also `gofmt -l .` and `go vet ./...`).

To start:
1. Enter your dealer details and licence numbers.
2. Add your products and source certificates.
3. Enter your opening stock as one receipt per lot, dated the day you start.

### Where your data is stored

Everything is in one JSON file named by `-data`, written with owner-only permissions. Each save goes to a temporary file first and is then renamed into place, so an interrupted write cannot damage the file. The tool binds to loopback and **makes no outbound network call of any kind**. Quantities are stored as exact thousandths of a unit and money as whole paise. No binary floating point is used in any balance or amount.

## Scope and accuracy

- **It is a register, not a compliance service.** It knows only what you enter. It cannot see a bag that was never entered or catch a date typed wrongly. An "objection" means the book itself shows something out of order. It is not a legal finding.
- **It does not do the fertilizer DBT / PoS reconciliation.** Subsidised fertilizer sales through the point-of-sale device are a separate process, handled by the Open MSME tool *Fertilizer DBT PoS reconciler*. Book the same sales here as sales against their memos.
- **It does not file anything.** It does not file monthly returns or stock statements, and it is not connected to any government portal. The monthly abstract gives you the figures to copy into whatever format your office asks for.
- **It does not decide what a dealer may stock.** It cannot tell whether a product is notified, whether its grade meets a standard, or whether a seed variety is notified. It only checks that each lot was bought under a certificate you recorded.
- **It does not compute seed validity from the date of test.** You type the "valid up to" date from the tag, because that printed date is what applies to the lot.
- **It does not handle pesticides or insecticides.** Their licensing is separate and not covered here.
- **The interface is in English only, and there is no multi-user access.** It runs on one machine. To back it up, copy the data file.

This is a record-keeping aid, not legal advice. Confirm the register format, returns and validity rules with your state agriculture department before relying on them.

MIT licensed.
