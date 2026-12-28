# Carrier Compliance & Dispatch Gate

**A carrier document portal and dispatch gate for 3PLs, brokers and shippers in India and the Philippines.**
Each carrier on your panel uploads its own RC, insurance, permit or LTFRB franchise, LTO registration,
PAN/GSTIN or TIN and bank proof through a private link. Your staff verify each document by reading it.
The gate refuses to tender a load to a carrier or truck whose verified documents do not cover **every
day of the trip**.

It is part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/), free and open-source
tools for micro and small businesses. One Go binary, standard library only, data on your own machine,
no outbound network calls.

## What it does

- **Carrier self-upload portal.** Each carrier gets a secret link (`/portal.html#<secret>`). Through it
  the carrier sees its own checklist, adds its trucks and uploads a PDF or photo of each document with
  the number and dates printed on it. A new link stops the old one working. The register keeps only a
  hash of the secret.
- **Document checklist and expiry tracking.** One checklist per market (below). Each line is about either
  the carrier or each of its trucks. An expiry board lists every line for every carrier and truck, failing
  ones first, then soonest to expire, with days left.
- **Verification status.** Uploads wait in a review queue. The verifier opens the document and types the
  number, the valid-from date, the expiry date and the trucks it names. **The carrier's own typing is
  hidden until the verifier decides**, so the verifier reads the paper instead of agreeing with the form.
  Any difference is recorded beside the reading ("expiry: uploaded 2027-02-15, verified 2027-01-15").
  A document can be rejected (with a reason the carrier sees) or later revoked. To correct a misreading,
  revoke it and upload the document again (on the carrier's behalf if need be); the new upload goes
  through review like any other. An insurance policy cannot be verified without its valid-from date.
- **Dispatch gate.** For a carrier, a truck and the trip's first and last day, the gate checks every
  switched-on line. It refuses a load if any line is missing, awaiting review, rejected or revoked, or
  not covered on every day of the trip. It also refuses a suspended carrier. "Tender this load" checks
  again and records the attempt, whether it is blocked or not, with a copy of the verdict. The tender
  log can be printed or downloaded as CSV.

## Who it's for

3PLs, freight brokers and shippers that hand loads to many small trucking companies and owner-operators,
and need proof that each truck's papers were in order on the day the load was given.

## The rules it implements

The checklist lives in one file, [`internal/carrier/catalog.go`](internal/carrier/catalog.go). **This tool
never works out how long a document lasts.** Every expiry date is read off the document by the verifier.

| Rule or format | What the tool does | Source (checked) |
|---|---|---|
| LTFRB franchise renewal (2026 change: no newspaper notice or hearing) | Philippine truck line is met by **either** a CPC (franchise) **or** an unexpired Provisional Authority; expiry read off the document | [GMA News](https://www.gmanetwork.com/news/topstories/nation/988401/ltfrb-franchise-renewal-process/story/) (via the catalog's law check, 22 Dec 2026) |
| Truck Provisional Authority valid one year (was 90 days) | Shown as a hint, marked "check current rules"; **never used to compute a date**. One older, undated report only | [PortCalls](https://portcalls.com/from-90-days-trucks-for-hire-provisional-authority-now-valid-for-one-year/) (law check, 22 Dec 2026) |
| LTO registration renewal: emission test (PETC) or PMVIC inspection; compulsory PMVIC still suspended | Reminder text on the LTO line says "emission test (PETC) or PMVIC inspection"; no assumption about how long a test result lasts | [Inquirer](https://newsinfo.inquirer.net/1504727/lto-clarifies-mandatory-vehicle-inspection-at-pmvics-still-suspended-vehicle-owners-can-choose-to-have-inspection-at-pmvic-or-petc), [Apex Engine](https://www.apexenginehq.com/blog/lto-vehicle-registration-2026/), [LTMS portals](https://ltmsportals.ph/vehicle-registration-renewal/) (law check, 22 Dec 2026) |
| Motor Vehicles Act 1988 s.39 (registration), s.66 (permits), s.146 (third-party insurance) | The "why" line on the three Indian truck lines; permit exemptions are not modelled (switch the line off) | [India Code, Act 59 of 1988](https://indiacode.nic.in/bitstream/123456789/1798/1/A1988-59.pdf) (29 Dec 2026) |
| PAN: five letters, four digits, one letter | Format check on PAN uploads and verifications | [Income Tax Department](https://www.incometaxindia.gov.in/w/how-pan-is-formed-and-how-it-gets-its-unique-identity-) (29 Dec 2026) |
| GSTIN: 2-digit state code, PAN, entity character, `Z`, check character (Luhn mod 36) | Format and check-character test, which catches a single mistyped character. State code list not checked | [python-stdnum `in_.gstin`](https://sources.debian.org/src/python-stdnum/2.2-1/stdnum/in_/gstin.py), [Razorpay](https://razorpay.com/learn/what-is-gstin-all-you-know-about-your-15-digits-gstin) (29 Dec 2026) |
| Philippine TIN: 9 digits plus a 3 to 5 digit branch code | Format check; stored as `123-456-789-00000` | [PwC Philippines](https://www.pwc.com/ph/en/taxwise-or-otherwise/2019/hey-my-friend-wheres-your-tin.html), [NetSuite docs](https://docs.oracle.com/en/cloud/saas/netsuite/ns-online-help/section_163523035593.html) (29 Dec 2026) |
| IFSC: four letters, a zero, six characters | Format check on Indian bank proof | [RBI](https://www.rbi.org.in/scripts/PublicationReportDetails.aspx?ID=695), [Wikipedia](https://en.wikipedia.org/wiki/Indian_Financial_System_Code) (29 Dec 2026) |

**Not settled, so left to you:** how long a truck-for-hire franchise lasts, the truck age limit, the LTO
registration cycle, and Indian permit and insurance terms. These were not confirmed, so the tool reads
each date off the document. Switch off any checklist line that your panel does not need. Each change is
logged with your name and shows how many trucks it clears or blocks. Your warning window (default 30 days)
is your own choice, not a rule.

### Checklist

| Market | Line | Covers | Accepted documents |
|---|---|---|---|
| IN | PAN | carrier | PAN card |
| IN | GST | carrier | GST registration certificate, **or** the carrier's own declaration of non-registration (your form; give it an expiry date such as the end of the financial year) |
| IN | Bank account | carrier | cancelled cheque or bank letter (account number + IFSC) |
| IN | Registration | each truck | RC (expiry = registration validity; the verifier may record "no expiry printed") |
| IN | Insurance | each truck | motor insurance policy |
| IN | Permit | each truck | state or national goods carriage permit |
| PH | TIN | carrier | BIR Certificate of Registration |
| PH | Bank account | carrier | bank certificate or passbook page |
| PH | LTO registration | each truck | Certificate of Registration + latest Official Receipt |
| PH | LTFRB | each truck | CPC (franchise) **or** Provisional Authority |
| PH | Insurance | each truck | motor vehicle insurance policy |

## The six ways it could mislead you, and what stops each

1. **A document valid today that lapses mid-trip.** The gate needs verified cover on every day from the
   trip's first to its last day. A document is valid through its expiry date. Two documents join only if
   the second starts by the day after the first ends, so a renewal bought early does not cover days before
   it starts. The verifier must type an insurance policy's valid-from date; for other documents it is
   optional, and a document with none is read as valid from before the trip.
2. **Trusting the carrier's typing.** Only the verifier's reading counts. That reading is typed blind and
   differences are recorded, and shown as a warning on every verdict that relies on that document. Pending, rejected and revoked uploads never count.
3. **No expiry recorded read as "never expires".** For any document that expires, the verifier must type
   the date or tick "no expiry date is printed". The tick is recorded as such.
4. **One truck or carrier typed two ways.** Plates are matched with case, spaces and punctuation removed.
   A document counts only for the carrier that uploaded it and only for the trucks the verifier ticked.
   The tool names the same plate on another carrier's list, and the same verified PAN, GSTIN, TIN or bank
   account on another carrier. It refuses a look-alike carrier name unless you tick "add anyway".
5. **A checklist switched off or changed later.** If every line is off, the gate blocks ("checking nothing").
   A line that is off still shows on every verdict with what it would have said. A tender keeps a copy of
   its verdict, so later changes cannot rewrite it.
6. **A failure that looks like success.** A mistyped GSTIN check character, an unknown document type, a
   file that is not a PDF, JPEG or PNG, a trip dated before today, a cut-off or empty data file, or a stored
   document changed after upload: each is refused with a message, never treated as empty or clear.

## Install and run

Needs Go 1.25 or later.

```sh
git clone https://github.com/sreenivas-sadhu-prabhakara/carrier-compliance-dispatch-gate
cd carrier-compliance-dispatch-gate
go build .
./carrier-compliance-dispatch-gate -addr 127.0.0.1:8080 -data ./carrier-compliance-dispatch-gate-data.json
```

Open <http://127.0.0.1:8080>. Run the tests with `go test ./...`.

**Reaching carriers.** With the default loopback address, the portal works only on this computer (for
example, a carrier at your office desk). For carriers' phones on your own Wi-Fi, start with
`-addr 0.0.0.0:8080` and send the link with `127.0.0.1` replaced by this computer's network address.
The staff console still answers only on this computer. The tool cannot reach carriers over the internet,
and it sends nothing itself: you pass each link on. For documents a carrier sends you some other way,
use "Upload on the carrier's behalf" on the carrier's page. These still go through review.

## Your data

- `…-data.json` is the register. `…-data.json.files/` holds the uploaded documents, named by their SHA-256,
  never by the original file name. Both are created readable only by the operating-system account that
  runs the tool (file mode 0600, folder 0700). Anyone with that account, or with administrator rights on
  the machine, can read them, including carriers' PAN, TIN and bank account numbers. Back up both together.
- The register is append-only. Carriers, trucks, uploads, decisions, suspensions, settings changes and
  tender attempts are added, never edited or deleted. Status is worked out by replaying the entries.
  The tool does **not** hash-chain the file. Someone who can edit the JSON can change history without
  detection. A changed uploaded document is detected, because its name is its hash.
- No request is logged. The portal secret travels after `#` and in a header, so it stays out of server
  logs, Referer headers and the query string.

## Scope and accuracy

- It checks the documents **you hold and have verified**. It does not check anything with the RTO/VAHAN,
  GSTN, the Income Tax Department, BIR, LTO, LTFRB, an insurer or a bank. A well-formed number can still be
  cancelled or belong to someone else.
- It does not make a carrier compliant, a load lawful or a truck roadworthy. It does not check driver
  licences, fitness certificates, PUC, e-way bills or contract terms. Your own fleet's papers belong in
  the sibling [Fleet Document Expiry Vault](https://sreenivas-sadhu-prabhakara.github.io/fleet-doc-expiry-vault/).
- "Today" is this computer's calendar date. A trip cannot start before today.
- No staff login: anyone at this computer can act, and each action records the name they type.
- No messages are sent to carriers. Reminders are on the expiry board, and you contact carriers yourself.

MIT licence.
