# CLAUDE.md

Multi-tenant SaaS for Indonesian rental-property owners (kos, kontrakan, ruko, plus
optional other business units). It replaces manual billing and bookkeeping (notebooks,
Excel). Core principle: **"Supervisor melihat, sistem bekerja"**. The owner-level
Supervisor never types data. Admin, karyawan and penyewa enter it, and the system
summarizes, reminds and reports.

## Project status (read first)

- **Phase A (slices 0 and 1) is built, backend and web, and closed (2026-11-01).**
  `services/api` has slice 0 (scaffold, RLS, CI) and slice 1: WhatsApp OTP login, sessions, the
  policy engine, built-in roles, members, `cmd/admin` to create organizations, properties, units
  with their billing terms and append-only price history (decisions 32 and 33), roles limited to
  one property, tenants, leases with planned end and move-out, charge types and fixed extra
  charges on the lease, and the tenant CSV import with its template. Its README says how to run
  it. Not built yet: invoices and everything after them (phase B onward), including metered
  amounts. The pilot organization is Suhwendi Corp (decision 34). The VPS provider and staging
  are planned for the last phase (F, slice 12, decision 31); until then checkpoints are shown on
  a local machine.
- **Web:** `apps/web` has every phase A screen (W1 to W9): login, organization picker, members
  and roles, properties and units with terms and prices, tenants and leases, and the import.
  Forms use react-hook-form with a zod resolver through one shared hook.
- **WhatsApp sending in development only.** `internal/messaging/twilio` sends through the
  Twilio sandbox in development (decision 35). In development `WHATSAPP_PROVIDER=devlog` writes
  messages to the API log instead, and only development may use it. GOWA was dropped on
  2026-11-07 (decision 43). The WhatsApp Cloud API adapter, inbound messages (webhooks), the
  message log and send pacing are slice 5, after the PT and Meta verification.
- **Plan and records** live in `docs/` (start at `docs/README.md`): the roadmap, how a slice is
  built, the decision log, the architecture, and one doc per phase. When a slice finishes,
  update its phase doc and the status table; when a decision is made, add it to
  `docs/plan/decisions.md`. Phase B (money in) is in progress: slice 2 (invoices, manual
  payments, FIFO allocation, corrections) is being built, on the defaults of decision 36.
- **Pull requests**: write the description from `.github/pull_request_template.md`, titled
  `[<phase><slice>] <what works now>` (guide and example in `docs/plan/pull-requests.md`). When
  opening a PR, use this template instead of a generic summary/changes/how-to-test body. No code
  blocks, no test output, no file-by-file list. Reviews follow
  `docs/plan/reviewing-pull-requests.md`: labelled inline comments (`blocking:`, `should:`,
  `question:`, `nit:`) plus one summary comment from `.github/review_template.md`, with the
  matching verdict.
- **Rules and skills**: Go style, patterns, security and testing rules are in
  `.claude/rules/golang-rules.md`. Go project layout is the `golang` skill
  (`.claude/skills/golang`). See "Go conventions" for what is specific to this project.
  Web rules (`apps/web`: server/client split, API client, `proxy.ts`, UI) are in
  `.claude/rules/nextjs-rules.md`.
- **Design is under revision.** `design/` (once added) is the reference for structure,
  copy and flows, but flows may still change. Confirm a flow before building it.
- **WhatsApp**: one platform-wide number for all organizations (decided), on the WhatsApp
  Business (Cloud) API only (decision 43, 2026-11-07). That needs a registered company (PT) and a
  verified Meta business we do not have yet. Until then devlog is the default for development and
  demos, and a test user who links Telegram gets their flows in that chat (demo only, decision
  42). Twilio's sandbox, Telegram and the coming Cloud API adapter all sit behind
  `MessagingProvider`, so switching never touches callers. See "Messaging".
- **Telegram** (decision 42, 2026-11-06): a demo channel only, like the Twilio sandbox. While
  WhatsApp is blocked by the Meta/PT limit, a platform bot shows that every flow works end to end
  (tagihan, reminders, promises, login codes, receipts) in development and staging with test
  accounts. Production stays WhatsApp. Being built.
- Ask before deviating from any decision marked **Decided** below.

## Decisions

| Area | Status | Choice |
|---|---|---|
| QRIS gateway | **Decided** | AutoGoPay. Never Midtrans. |
| Money | **Decided** | Integer rupiah (`int64` in Go, `bigint` in Postgres). Never floats. |
| Timezone | **Decided** | Asia/Jakarta for every date rule (H-3, H0, payroll day, ...). |
| Penyewa auth | **Decided** | No accounts. Signed per-invoice token links. |
| Staff auth | **Decided** | OTP over WhatsApp (admin, karyawan, Supervisor). Development and staging demos may send the code over Telegram to a linked test account (decision 42). |
| Authorization | **Decided** | RBAC in the style of AWS IAM: `resource:verb` permissions, policy documents with Allow/Deny statements, default deny, explicit Deny wins. Details in "Authorization (RBAC)". |
| Multi-tenancy | **Decided** | `organization_id` on every business row, enforced in app layer AND Postgres RLS. |
| Provider interfaces | **Decided** | `MessagingProvider` (adapters: `twilio`, `telegram` (decision 42), `devlog` for development, a Cloud API adapter in slice 5), `BankTransferProvider`, and an AutoGoPay client, each with fakes. `DisbursementProvider` is deferred (see Disbursement). |
| Web / API / data / infra | **Decided** | Next.js 16 App Router PWA (React 19, TypeScript strict) + Tailwind 4 (one responsive app), TanStack Query, shadcn/ui, Go API and worker (one module, two binaries), PostgreSQL, Redis for the queue, Docker Compose on a VPS. |
| Data layer | **Decided** | sqlc over pgx v5 with goose SQL migrations, no ORM. ent was compared and rejected: money rules are easier to review and safer as plain SQL, and the team is new to Go. |
| Libraries and tooling | Tentative | chi, pgx v5, goose, asynq on Redis (replaces BullMQ), OpenAPI contract with oapi-codegen for Go and Orval for the web (TypeScript types, request functions and TanStack Query hooks through one axios mutator; replaces `packages/shared`), react-hook-form with a zod resolver for forms (zod only for friendly early messages, decision 20), S3-compatible storage (R2), Caddy, GitHub Actions with GHCR. Queue library is revisited after slice 3 (River, Postgres-backed, is the alternative). |
| WhatsApp account | **Decided** | ONE platform-owned number sends for every organization. No per-org WA numbers or tokens. It runs on the WhatsApp Business (Cloud) API ("WhatsApp provider" below, decision 43). |
| Telegram | **Decided** | Demo only (decision 42), like the Twilio sandbox (decision 35): development and staging, with test accounts, to show every flow end to end while WhatsApp is blocked. Config refuses it in production. ONE platform bot per environment (BotFather), no per-org bots. Test tenants and staff link their chat with a one-time deep-link code and get their messages there; anyone not linked gets WhatsApp (devlog in development). See "Messaging". |
| WhatsApp provider | **Decided** | The WhatsApp Business (Cloud) API only, integrated directly, once a PT and a verified Meta business exist (decision 43, the user's decision of 2026-11-07). GOWA is dropped: its number was restricted on 2026-11-01, and an unofficial gateway puts the shared number at risk. This is the only production messaging; no production provider is chosen before it (there is no production until phase F). Until then devlog is the default for development and demos, a test user who links Telegram gets their flows in that chat (demo only, decision 42), and Twilio's sandbox (decision 35) stays for development; no WhatsApp provider runs in production before the Cloud API, and go-live waits for it (decision 67). Staging may use devlog and Telegram for demo users (decision 67), never production. All sit behind `MessagingProvider`; templates have names and ordered parameters and buttons carry both a payload and a link, so the Cloud API is a new adapter, not a rewrite. |
| Disbursement | Deferred | No `DisbursementProvider` for now: payroll is paid by hand and recorded in the app, as in the design. Revisit (Flip for Business or Xendit) only if the owner wants the app to send money. Confirm by week 14 of the project plan. |
| Bank transfer | **Decided** | Manual for now (decision 38): the payment page shows the organization's bank account and asks for the tenant's name in the transfer note, and the admin records the transfer as a manual payment. The proof photo upload comes in slice 6. No virtual-account provider yet; a static VA per tenant or bank-mutation polling (e.g. Moota) can be added later behind `BankTransferProvider`. |

## Stack and architecture

- **Repo**: `apps/web` (Next.js, pnpm), `services/api` (Go module: `cmd/api`, `cmd/worker`,
  `cmd/migrate`, `internal/<domain>` per build slice, `db/migrations` for goose, `db/queries`
  for sqlc), `api/openapi.yaml`, `infra/` (compose files, Caddyfile, backup scripts).
- **Contract**: `api/openapi.yaml` is the shared source of types. Go request and response types
  are generated from it into `internal/httpapi/apigen` (`make api-gen`, models only; handlers
  are hand-written chi handlers) and CI fails on stale output. In development the API serves
  Swagger UI for it at `/docs`; staging and production do not. TypeScript types will come from
  the same file. Update the spec first when an endpoint changes. The Go API validates all
  input, rejects unknown JSON fields, and answers errors as `{"error":{"code","message","field"}}`
  with Indonesian messages; clients branch on `code`. Zod in the browser is only for friendly
  form messages.
- **Lists** (decision 28): every list that can grow takes `page` (from 1) and `pageSize`
  (default 20, max 100) and answers `{items, page, pageSize, total}`, in a fixed order with the
  id breaking ties. Search (`q`), filters and `sort` run on the server, each from a whitelist
  (an unknown value is a 400); `total` counts only what the caller may see. Small bounded lists
  (charge types, collector candidates) stay plain arrays.
- **Routing**: Caddy on one domain. `/api/*` and `/webhooks/*` go to the Go API, everything
  else to Next.js, so there is no CORS. `Referrer-Policy: no-referrer` on `/t/*` and `/r/*`
  (the pemegang porsi report page, decision 64).
- **Data access**: sqlc over pgx v5, no ORM. Every query runs inside one of two scopes, set
  per transaction with `set_config(..., true)`:
  - `WithOrgTx` sets `app.org_id`: one organization's data and its members' names.
  - `WithAuthTx` sets `app.scope = 'auth'` and, once known, `app.user_id`: staff users, OTP
    challenges and sessions, plus the signed-in user's own memberships. No organization data.
    Only the auth, member and org packages call it.
  RLS policies read the scope through `app_org_id()`, `app_user_id()` and `app_in_auth_scope()`,
  which return NULL when unset, so a missing scope matches no rows. The app role does not own
  the tables and has no BYPASSRLS. Migrations run as a separate owner role.
  Five narrow lookups run before any scope exists (decision 39): `active_organization_ids()`
  (the worker's per-organization fan-out), `payment_link_lookup(token hash)` (the tenant payment
  page), `autogopay_webhook_lookup(webhook id)` (AutoGoPay's callbacks),
  `telegram_link_code_lookup(code hash)` (the Telegram bot's `/start <code>`) and
  `telegram_chat_organizations(chat id)` (the bot's `/stop`). Each is a `SECURITY DEFINER`
  function that returns ids only (organization, link or code), never another column, so not a
  key or its ciphertext; everything after it runs in `WithOrgTx` for that organization. They are
  not a third scope: no other query runs without one. Each turns on its own setting, and one
  policy lets only the migration role read its one table while it is on.
  `TestActiveOrganizationIDsIsTheOnlySecurityDefiner` lists them, so a new one is reviewed.
- **Queue**: asynq on Redis with `appendonly yes` and `maxmemory-policy noeviction`. The
  scheduler runs in Asia/Jakarta. A task ID only blocks duplicates while the first task is
  pending, so correctness comes from database unique keys and idempotent handlers. Reconcile
  jobs cover a lost enqueue.
- **Staff login**: a 6-digit code over WhatsApp, valid 5 minutes and 5 tries, stored as an HMAC
  keyed by `AUTH_SECRET`. A new code cancels the previous one. Per phone, Redis allows 3 code
  requests and 10 verify attempts per 15 minutes. A code request answers the same whether or
  not the number is registered.
- **Sessions** live in PostgreSQL (`staff_session`, SHA-256 of the token). The `cf_session`
  cookie lasts 30 days and is HttpOnly, SameSite=Lax and Secure outside development.
  State-changing requests from a browser must come from an origin in `ALLOWED_ORIGINS`.
- **Time**: embed tzdata, store UTC `timestamptz`, compute date rules in Asia/Jakarta with an
  injected clock.
- **Infra**: Docker Compose on a VPS. Only Caddy publishes ports. The worker runs the API
  image with a different command. Staging is a separate small VPS. Backups are a nightly dump
  plus WAL archiving to R2, with a monthly restore drill.
- **Go style**: follow `.claude/rules/golang-rules.md` (see "Go conventions"). Project rule on
  top of it: no goroutines inside request handlers, use the queue.

## Go conventions

Rules live in `.claude/rules/golang-rules.md` and layout in the `golang` skill. This section
records only what is specific to this project. Where a default there conflicts with a decision
in this file, this file wins.

**Overrides of rule and skill defaults**
- **Data layer**: sqlc over pgx v5, no ORM. The skill's default of ent (and ogent for generated
  REST) is not used: we want SQL-first queries, RLS through `WithOrgTx`, and a hand-written
  OpenAPI contract as the source of truth.
- **sqlc guardrails**:
  - CI runs `sqlc diff`, so generated code can never be stale.
  - No `UPDATE` or `DELETE` queries on payment, allocation, correction or invoice line tables.
    A database trigger also rejects them, so a hand-written query cannot bypass the rule.
  - `depguard` forbids importing the pgx pool outside the store package, so every query goes
    through `WithOrgTx`.
  - An integration test connects as the app role, sets organization A and expects zero rows
    from organization B in every business table. Write it in slice 1.
- **Mocks**: provider interfaces (`MessagingProvider`, `BankTransferProvider`, the AutoGoPay
  client) get hand-written fakes plus contract tests, not `mockgen` mocks. testify is fine for
  assertions.

**Layout (the skill's checklist, applied)**
- The Go module lives in `services/api`. Its module path matches the repository URL, lowercase
  with hyphens, and is currently `github.com/farrelfauzan/cashflow-app/services/api` (change
  it with `go mod edit -module` if the repository lives elsewhere). No `pkg/`, since nothing
  is a public library. `main`
  packages in `cmd/` stay thin: load config, wire dependencies, call `Run()`.
- **Architecture**: modular monolith, one package per domain under `internal/`, thin handlers,
  domain logic independent of HTTP and the queue. Not full clean or hexagonal layers; the
  provider interfaces are the only ports. Add `depguard` import rules once the packages settle.
- **Dependency injection**: constructors take interfaces and are wired by hand in `main()`. No
  DI library and no `init()` wiring.
- Repo root has the `Makefile` (build, test, lint, run for both apps) and `.gitignore`.
  `.golangci.yml` lives in `services/api`.
- The architecture and DI choices are Tentative. The skill asks the developer to choose, so
  confirm both in slice 0.

**12-factor**: config from environment variables, validated at startup so a bad value stops
the process. Logs go to stdout as JSON. Processes are stateless (sessions live in PostgreSQL).
Shutdown is graceful. Migrations run as the one-off command `cmd/migrate`.

**Style points that matter here**
- Accept interfaces, return structs. Define interfaces where they are used, 1 to 3 methods.
- `context.Context` first on anything that does I/O. Wrap errors with `%w`, use sentinel errors
  for expected cases (`ErrNotFound`), never discard an error, never panic for flow control.
- Never send internal error text to a client or back to a webhook caller. Log the detail on the
  server and return a code with a generic message.

**Security**
- Set `ReadTimeout`, `WriteTimeout` and `IdleTimeout` on `http.Server`. Wrap every request body,
  webhooks included, in `http.MaxBytesReader`. HSTS and the other security headers are set in
  Caddy.
- Use `crypto/rand` for tenant link tokens, OTP codes and anything secret. Compare HMACs with
  `hmac.Equal` and other secrets with `crypto/subtle`.
- Parameterized queries only. Dynamic filters go through sqlc optional arguments, never string
  concatenation.
- Rate limiting uses Redis counters (OTP, WhatsApp sends per organization). `x/time/rate` is for
  in-process limits.
- CI runs `govulncheck ./...`, `go vet`, `golangci-lint` and `go test -race`. Dependency changes
  are reviewed in PRs.

**Observability**: `slog` JSON to stdout. Metrics at `/metrics` on an internal port that Caddy
does not route. OpenTelemetry tracing and a Prometheus scrape stack are added when needed, not
at launch. `pprof` in development only. Errors go to Sentry's free tier with personal data
scrubbed: no phone numbers, tokens or names in events (decision 67).

## UX rules

- All user-facing copy is **Bahasa Indonesia**. Code, identifiers and comments are English.
- Many users are 40+: body text ≥16px on iPad and desktop and ≥14px on phone, high contrast,
  touch targets ≥44px, **one primary action per screen**.
- Targets: iPad 1180×820 and desktop 1440×900 (Supervisor and admin), phone 390×844 (penyewa
  and karyawan).
- Palette: ink `#1E2A2B`, cream `#F5F3EE`, accent `#1D6B63`, warning `#B4530F`; inside the logo
  only, coin `#F5B82E` and coin ring `#C7870B` (logo option 3, decision 44). Font: Plus Jakarta Sans.
- Rupiah format: `Rp1.250.000` (dot thousands separator, no decimals).

## Roles

- **Supervisor**: reads everything. Approves payroll, large expenses, the opening balance and
  cash adjustments, the monthly owner report and money-control setting changes (iPad, or the link
  in the approval notice).
- **Admin**: manages tenants and units, checks manual payments, makes corrections, manages
  employees (pay, kasbon, overtime, bonus), checks payroll and records payroll payments, records
  expenses, the cash book's opening balance and adjustments, share holders and payouts.
- **Karyawan**: visit list, records cash collected and visit outcomes, records maintenance
  expenses (their own).
- **Penyewa**: WhatsApp plus the payment page only. No account.
- **Pemegang porsi**: receives the monthly WA report and a link to a read-only page of their own
  share (decision 64).

These are the built-in roles. "Authorization (RBAC)" below defines what each may do.

## Authorization (RBAC)

AWS IAM style. Authentication says who the member is (WhatsApp OTP). Authorization says what
they may do inside one organization. RLS separates organizations, RBAC separates what members
of the same organization can do. Both must pass.

- **Permissions** are `resource:verb` strings: `invoice:read`, `payment:record`,
  `correction:create`, `payroll:approve`, `expense:approve`, `settings:update`, `member:manage`.
  `*` is a wildcard (`invoice:*`, `*:read`).
- **Policies** are documents of statements: `Effect` (`Allow` or `Deny`), `Action` (permissions),
  optional `Resource` (scope such as `property/<id>`) and optional `Condition`.
- **Roles** are named sets of policies. A **membership** (a staff user inside one organization)
  holds one or more roles, optionally scoped to properties. The same phone can have different
  roles in different organizations.
- **Evaluation**: default deny. An explicit `Deny` beats any `Allow`. Otherwise any matching
  `Allow` wins. The evaluator is a pure function with table tests.
- **Conditions** use a short list of keys at launch: `"property": "assigned"` (the record's
  property is one the member is assigned to), `"self"` (the record is owned by or assigned to
  the member), `"actor"` (the member already acted on the record) and `"amountAtMost"` (rupiah).
  When the request lacks the data a condition needs, an Allow does not grant and a Deny still
  denies, so missing data always fails closed.
- **Guardrails** are Deny statements applied to every principal before any role, like an AWS
  SCP. No role can override them.
- **Built-in roles** are managed policies defined in code and versioned with releases:
  Supervisor, Admin, Karyawan. Custom roles per organization are stored as policy documents in
  the database. The data model supports them from day one, the editor screen is not designed yet.
- **Intent of the built-in roles** (initial, confirm against the screens):
  - Supervisor: read everything, plus `payroll:approve`, `expense:approve`, `ledger:approve`,
    `distribution:approve` and `settings:approve` (decisions 61, 63 to 65). No other writes.
  - Admin: manage property, unit (its terms and prices included), tenant and lease (extra
    charges included); `charge:record`, `payment:record`, `payment:check`, `payment:proof`,
    `correction:create`, `employee:read` and `employee:manage`, `payroll:check`,
    `payroll:record`, `expense:create`, `ledger:adjust`, `distribution:manage`, `charge:manage`
    (charge types), settings, members. Employees, payroll, payslips and charge types are
    organization-wide, so a property-limited Admin gets none of them (decisions 15, 59, 65).
    Cannot approve. May grant the Admin and Karyawan roles (`role:assign` on `role/admin` and
    `role/karyawan`), never Supervisor. Supervisors are set when the organization is created.
  - Karyawan: `visit:*`, `cash:record`, `charge:record` (meter amounts) and `payment:proof`
    (sending a tenant's transfer photo for the admin to check, decision 49) on assigned
    tenants, read their own commission, and `expense:create` and `expense:read` on their own
    expenses (decision 60; a role limited to a property only there).
- **Separation of duties** (guardrail): whoever checked a payroll run (any version) or ran the
  recompute being approved cannot approve it or send it back; whoever recorded an expense or paid
  it personally cannot approve it; whoever created a cash adjustment or the opening balance,
  recomputed an owner report or proposed a settings change cannot approve it (`"actor": true`
  denies; decision 61). Nobody confirms their own cash deposit (decision
  46.3): the service refuses it and a table CHECK rejects it.
- **No self-granted access** (guardrail): nobody runs `member:manage` on their own membership.
- **Changing roles** needs `member:manage` on the member and `role:assign` on every role that is
  added or removed.
- **Not RBAC principals**: penyewa and pemegang porsi have no accounts. A penyewa link token
  grants only `invoice:read`, `payment:attempt`, `promise:create` and `payment:proof` (sending a
  photo of a bank transfer, which the admin checks; slice 6; staff send one for a tenant through
  RBAC with the same action, decision 49) on that one invoice or lease, and, in demo
  environments only (decision 42), `telegram:link`: linking a Telegram chat to that
  tenant, which replaces the tenant's earlier link and tells the earlier chat. Pemegang porsi
  receive the WA report; its per-holder link token grants reading only that holder's lines of
  that one report (decision 64).
- **Enforcement**: the service layer calls `authz.Service.Authorize(ctx, tx, principal, request)`
  inside the transaction that makes the change, for every API handler and every queued job, not
  only in middleware or the UI. `Check` is the same without a transaction, for checks that must
  run before one opens. A WA button resolves the organization from its payload, then the member
  by phone inside that organization, then runs the same check. Unknown actions are denied.
- **Audit**: every denied check, and every allowed sensitive action (money, approvals,
  corrections, role changes), goes to `audit_log` with actor, action, resource and organization.
  Denials are written in their own transaction so they survive the caller's rollback; allowed
  actions are written in the caller's transaction so they commit only with the change.
  `audit_log` is append-only (privileges revoked and a trigger) and ordered by `seq`.
- **The catalog** in `internal/authz/catalog.go` lists every action. A policy that names an
  action outside it fails validation, so typos cannot silently grant nothing. Adding an action
  means updating the catalog and the role matrix test.
- Code lives in `internal/authz`. `GET /api/orgs/{orgId}/me` returns each action as allow,
  conditional or deny for the UI; the server still checks every request.

## Domain model (minimum)

organization, property, unit (with the terms it offers), unit_price (append-only price history
per unit and term), tenant, lease (with its term), charge_type, lease_charge, metered_charge,
invoice, invoice_line, payment, payment_allocation,
payment_promise (+ promise_version), qris_attempt, va_account, cash_deposit, correction,
employee, employee_pay (append-only pay history), lease_collector_change (append-only),
kasbon, kasbon_repayment, payroll_adjustment, payroll_run, payroll_computation (versioned),
payslip, payslip_line, payroll_run_event, payroll_payment (manual record), expense, expense_line,
expense_event, cash_opening, cash_adjustment, share_holder, share_allocation (versioned per
asset: a property, or a business unit from slice 11), distribution_report, distribution_payment,
settings_change, business_unit and its book entries (Usaha lain, decision 66), message_log,
audit_log, settings, staff_user, membership, role, role_assignment (a built-in role key or a
custom role id), otp_challenge, staff_session.

## Invariants (never break these)

- **Tenant isolation**: no cross-tenant query anywhere, including jobs and webhooks.
  Payment webhooks resolve the organization from the account or key before touching data.
  WhatsApp is one shared number, so inbound WA messages resolve the org from the reply
  context (message id → `message_log`) or the button payload, never from the phone number
  alone: one phone can be a tenant or staff member in several orgs. If it's still
  ambiguous, ask the sender to choose.
  Per-org secrets (payment keys) are encrypted at rest.
- **Authorization**: default deny. Every handler and job checks permission through `authz`,
  and denials and sensitive actions are audited. See "Authorization (RBAC)".
- **FIFO allocation**: every payment pays the open invoice with the oldest period first. One
  payment can split across invoices via `payment_allocation`. Overpayment becomes credit and
  auto-applies to the next invoice.
- **No minimum partial payment, no interest, no late fees.**
- **Corrections are append-only** with a mandatory reason, and show up in the Supervisor report.
  Never UPDATE or DELETE money rows to fix them.
- **Promise edits create a new version**. Keep the full history.
- **Idempotency**: QRIS tasks keyed by `transaction_id` and backed by a database UNIQUE
  constraint. Payroll payment records keyed by payslip id.
- Refunds of double payments only with admin approval. The default is credit.
- **Unit prices are append-only**: a price change adds a row with its effective date; rows are
  never updated or deleted.
- **Invoice lines are append-only**, inserted with their invoice, and add up to the invoice
  amount. A wrong line is fixed with a correction on the invoice, never by editing the line.
- **Money-out rows are append-only** (decisions 57 to 64): pay history, kasbon and its
  repayments, payroll adjustments, payslips and their lines, payroll payments, expenses and
  their lines, cash adjustments, owner report lines and payouts. A wrong one is voided or offset
  by a new row, never edited. An approved payroll month and an approved owner report are frozen.

## Billing and reminders

- A lease is billed every 1, 3, 6 or 12 months (its term, decision 32), or every N months for
  a unit's custom term (decision 33): besides the four standard terms a unit may offer one term
  of 2 to 60 months other than 3, 6 or 12, which the admin types, and it behaves exactly like the others. A unit lists
  the terms it offers, each with its own price typed by the owner, not months times the monthly
  rent; by default a ruko offers 12 months and a kos, kontrakan or other unit 1, and at least
  one term stays on.
  A lease picks one offered term when it is created and keeps it; another term is a new lease.
- Each lease bills on the anniversary of its own start date, in advance, one period per term: a
  monthly lease starting 15 Oct has periods 15 Oct to 14 Nov (due 15 Oct), 15 Nov to 14 Dec (due
  15 Nov), and so on; a 3-month one has 15 Oct to 14 Jan, then 15 Jan to 14 Apr. The first
  period is full, with no proration. A start on the 29th to 31st is due on the last day of
  shorter months, always counted from the start date (31 Jan, 28 Feb, 31 Mar).
- Prices are an append-only history per unit and term (amount, effective-from date, who, when),
  never edited or deleted. A period's rent is the price in force on the day its invoice is
  made, so a new price reaches a monthly tenant at the next month's invoice and a yearly tenant
  at the next yearly one; there is no price lock per lease. A price takes effect today or later
  (Asia/Jakarta) and after the day the unit's newest invoice was made; on the same effective date
  the latest recorded row wins.
- A lease starting within the lead time is invoiced as soon as it is saved (the daily run is the
  safety net); a lease booked further ahead is invoiced by the daily run, like any other. The
  start date can change only until the lease's first invoice exists. An invoice belongs to the
  month of its period, which for a regular invoice is the month of its due date (dashboard
  filters, "Tagihan November").
- An invoice not fully paid by its due date is debt (tunggakan) from H+1. Debt stacks: what a
  partial payment leaves stays open, FIFO pays the oldest period first, and the tenant always
  sees one total to pay, while each invoice stays its own row.
- A lease entered late (its start date is before the day it is saved, as in the tenant import)
  is invoiced for every period since its start date, by default; its past periods are due on
  the day it is entered and its current period 7 days after. Started 15 Sep and entered 28 Oct
  gives 15 Sep to 14 Oct, due 28 Oct, and 15 Oct to 14 Nov, due 4 Nov, then 15 Nov as usual. The
  admin can skip periods the owner collected by hand with "Mulai tagih dari" (a period start of
  the lease's term; also an import column). A wrong invoice is fixed by a correction, never
  deleted.
- When a tenant says they will not continue, the admin sets the lease's planned end date
  ("Rencana keluar", the tenant's last day). No invoice is generated for a period that starts
  after it, and one already generated is cancelled by a correction with the reason "sewa tidak
  diperpanjang"; its reminders stop, while older debt and its reminders stay. For a longer term
  the rule applies per period of the term. Money already paid on a cancelled invoice goes back
  through FIFO and the rest becomes credit. Setting the date
  checks `correction:create` as well as `lease:manage` when it cancels or restores an invoice.
  A move-out cancels, the same way, any invoice for a period that starts after its end date,
  before the arrears rule applies. A period the tenant started is billed in full, with no
  proration and no refund unless an admin approves one.
- Invoices per period. Each invoice has lines: the rent plus the lease's extra charges (listrik,
  air, Wi-Fi, parkir, kebersihan): fixed monthly amounts set on the lease, billed per period as
  the amount times the term's months, and metered amounts recorded per month and billed once,
  on the next invoice generated after they are recorded. Lines are snapshotted when the invoice
  is generated and never recomputed; the invoice total is the one amount FIFO allocation pays.
  A missing meter amount never delays the invoice.
- A metered amount can be edited until an invoice line bills it; then it is locked (the service
  refuses and a trigger rejects the update), and fixes are corrections on the invoice. Metered
  usage recorded after the last regular invoice goes on one final invoice at move-out (at most
  one per lease), which the move-out-with-arrears rule treats like any other open invoice.
- WA: H-3 (invoice + pay link), H0, H+3. At H+7 the tenant joins the karyawan visit list.
  Reminders stop the moment the invoice is fully paid.
- Rollover message: "Tagihan Desember Rp X + sisa November Rp Y = Rp Z" with one pay link.
  Messages show an invoice's line breakdown as one template parameter.
- `payment_promise` belongs to the tenant or lease, not to one invoice. Fields:
  promised_date, promised_amount (null = all outstanding at that time),
  kind = `specific_date | with_next_invoice`, source = `tenant_page | karyawan | admin`, note.
  The tenant sets it freely with no approval (admin and karyawan are notified).
  Status: `active → kept | partially_kept | broken`.
- While a promise is active: suppress H+3/H+7 for the covered arrears and send one
  reminder at H-1 of promised_date. Broken promise: send a link to make a new promise,
  no penalty. After N broken promises (org setting, default 2) the tenant joins the visit list.
- Dashboard and the Supervisor's weekly WA report: total arrears per tenant and the age
  of the oldest unpaid invoice.
- Owner reports show gross income and clean income. Gross income is all money collected (rent
  plus extra charges). Clean income is the rent (the rent lines of the invoices) minus the costs
  the owner records: maintenance, payroll and other expenses. Extra charges never count toward
  clean income. It is shown per property and unit where a cost belongs to one, and both figures
  drill down to the underlying rows (invoice lines, expenses, payroll payments). Extra charges
  are not a separate report category. Decided for the report (decision 64): rent counts as
  collected, a multi-month payment spread evenly over its period's months; organization-wide
  costs are split across properties by rent collected that month; the bills the owner pays
  behind extras ("Utilitas") are left out of clean income like the extras; pemegang porsi
  shares use clean income, and a month with a loss pays nothing and carries the loss forward.
- The cash book is a view over the append-only money rows: money in hand = opening balance +
  money in − money out (decision 63). A cash deposit moves cash between holders and is not
  income. Beranda and Pembukuan read the same figure.
- **Usaha lain** (decision 66): a business unit (warung, laundry, parkir, other) has its own
  income and expenses with photos. Its money is tagged to the unit and kept apart from rent in
  the cash book and the rent figures, and the unit can be an asset for pemegang porsi shares.

## Payments

### QRIS (AutoGoPay)
Docs: https://autogopay.site/docs/autogopay-api.md. Base `https://v1-gateway.autogopay.site`,
`Authorization: Bearer <API key>`. Endpoints: `POST /qris/generate {amount}` (Rp1 to
Rp10.000.000, valid 15 minutes), `/qris/status`, `/qris/cancel`, `/transactions`.
Webhook `transaction.received`, header `X-Signature` = HMAC-SHA256(raw body, API key), so
the API needs the raw body. Statuses: pending, settlement, expire, cancel.

The WA message links to OUR page. The QR is created only when the tenant opens it
(the page is Next.js, the `/api` and `/webhooks` routes are the Go API, same domain):
- `GET /t/:token` payment page (summary; pay full / partial / make a promise)
- `POST /api/t/:token/qris {amount}` creates a qris_attempt and cancels any previous live one
- `GET /api/t/:token/qris.png` server-rendered PNG with amount, unit and expiry; 410 if expired or paid
- `GET /api/t/:token/status` polled by the page
- `POST /webhooks/autogopay/{webhookId}` finds the organization from the id, verifies the
  signature with its key, then enqueues
- Task `qris-paid` (asynq TaskID = organization id + transaction_id; the payment insert also has
  a UNIQUE key).
  Task `qris-reconcile` every 30 min + nightly checks pending attempts against `/qris/status`.
- One QR is at most Rp10 juta (AutoGoPay's limit) and at most what the tenant owes; the API
  refuses more (`qris_amount_above_limit`, `qris_amount_above_outstanding`), so a QR never
  overpays (decision 40). When the tenant owes more than Rp10 juta, the payment page offers a QR
  of Rp10.000.000 and says the rest is paid by a next QR or bank transfer; bank transfer stays
  available. Choosing any partial amount comes in slice 4 (W16 "QRIS bayar sebagian").

### Bank transfer
Manual instructions for now (decision 38). The payment page shows the organization's bank
account (bank, account number, holder) and asks the tenant to put their name in the transfer
note. The admin records the transfer as a manual payment, so FIFO and credit apply as usual.
The tenant's "Kirim bukti transfer" photo arrives in slice 6 with uploads, the malware scan and
the "Antrean cek" queue. `BankTransferProvider` stays for a later adapter: a static open-amount
VA per tenant (auto-matched) or bank-mutation polling, where unmatched transfers go to
"Antrean cek". Bank transfer is always offered; for a total above Rp10 juta it pays everything
at once, where QRIS takes at most Rp10 juta per QR.

## Negative cases (each must be handled AND tested)

- **A**: partial payment, promise by date, rollover to next month, broken promise, overpayment → credit.
- **B**: QR expired → "Buat QR baru", invoice unchanged. Paid but status stuck → "sedang dicek",
  reconcile resolves it. Double payment → credit. Transfer without code or wrong amount →
  admin queue. Karyawan cash short → tenant gets a WA receipt the moment cash is recorded
  (always with its photo, decision 50), so the gap shows in the admin queue. AutoGoPay down →
  fall back to bank transfer.
- **C**: WA undeliverable → dashboard flag + karyawan visit task to get a new number.
  Forwarded pay link → per-invoice link shows name + unit. Disputed amount → correction
  with reason. Move-out with arrears → org setting (deduct deposit first, or keep billing).

## Payroll

One run per organization per calendar month (decision 57), computed on day X, approved by day
Y, paid by day Z (settings; default the 25th, 27th and last day). Payslip = base (the pay in
force on the month's last day, no proration) + collection commission + overtime + bonus −
deductions − kasbon + reimbursements. A run's computations are versioned and read every input
as of a timestamp, so a recompute gives the same result; an approved month is frozen.
Commission (decision 58): a fixed amount per invoice (setting, default Rp10.000) of the tenants
the employee collects, paid by the due date plus a grace (setting, default 0), on full payment
or per instalment (setting), counted on rent only: extra charges earn no commission, and a partly
paid invoice counts its rent share in proportion to its lines. It goes to the lease's collector
when the payment was recorded, whatever the method; no clawback. Only employees marked
commission-eligible earn it, and each allocation counts in exactly one approved run (the window
since the previous approved run), so nothing is paid twice. Kasbon is deducted by its agreed
instalment, never taking take-home pay before reimbursements below zero (decision 59). A personal
expense is reimbursed as its own payslip line, never reduced by kasbon (decision 60).
Flow: admin checks → Supervisor approves or sends back with a note (iPad, or the link in the
approval notice: Telegram until slice 5, then WhatsApp) → admin pays by hand (cash or own bank
transfer) and records each payment (date, amount, optional proof photo; any difference from the
payslip stays visible) → WA payslip to the employee, always, once. The app never sends money.
Recording is idempotent per payslip id.

Deferred: automatic transfer through a `DisbursementProvider` (prepaid deposit balance check,
idempotency key = payslip id, bank account name inquiry, per-transfer webhook, "Kirim ulang
yang gagal" retrying only the failed ones). Not built unless the owner asks.

## Messaging

`MessagingProvider` interface (`internal/messaging`). Callers send a template name, its
parameters and optional buttons; the adapter turns that into what its provider accepts.
Every message goes to `message_log` with its status and `organization_id`.

**Adapters**
- `telegram` (decision 42, demo only: config refuses it in production): the environment's bot
  through the Bot API, with the token in `TELEGRAM_BOT_TOKEN` (a secret: validated at startup,
  never logged, never in an error, never sent anywhere). A bot can message only a chat that
  pressed Start, so a recipient is reached on Telegram only after linking with a one-time
  deep-link code: a test tenant from the payment page, a test staff member from the app. The
  code is fresh randomness, never the payment link token. The chat id is stored for that tenant
  or staff user, never matched from a phone number. Every template is sent as plain text, with
  buttons as URL buttons. Development reads updates by polling (`make telegram-poll`), so no
  tunnel is needed. Tests use an `httptest` server like `twilio`.
- `twilio` (decision 35): Twilio's Messages API with basic auth (`TWILIO_ACCOUNT_SID`,
  `TWILIO_AUTH_TOKEN`) from `TWILIO_WHATSAPP_FROM`. A template named in `TWILIO_CONTENT_SIDS`
  (`login_code=HX...`) is sent as that Twilio Content template, its parameters numbered in the
  template's order and then its button links; any other template as rendered text, which Twilio
  refuses with 21654 on the user's sandbox. Twilio's error codes map to `ErrRateLimited`,
  `ErrUndeliverable` and `ErrNotConnected`, and any other refusal to `ErrNotConnected`, which is
  logged as an error and shown to users as a 503. Today it is a Twilio sandbox, so config refuses
  `twilio` outside development until a verified sender exists. The sandbox reaches only phones
  that joined it, only within 24 hours of the phone's last message (an unapproved Content
  template does not lift that). Twilio refuses some sends at once and fails
  others later, which the app cannot see before status callbacks (slice 5).
- `devlog` (development, and staging for demos, decision 67; never production): renders the
  message and writes it to the log.
- Cloud API (slice 5, once a PT and a verified Meta business exist; decision 43): templates
  registered with Meta and approved under the same names, parameters in the same order, native
  reply buttons using the payload and URL buttons for our pages. The access token and app secret
  are secrets in the environment, never logged.

**Templates** live in `internal/messaging/templates.go`: a name, ordered parameters and the
Bahasa Indonesia text. `messaging.Render` fills them and fails on an unknown template, a
missing or extra parameter, or a button without a link, so mistakes never reach a chat.
Every template names the organization or property in its body (tenants see the platform's
display name, not their landlord's). The login code is the one platform message and names
none.

**Buttons** carry an opaque `Payload` (maps back to org + invoice, lease or payroll run) and a
`URL` to our page that does the same thing. A provider without reply buttons sends the links
(devlog as text, Telegram as URL buttons): "Setujui" (Supervisor), "Bayar" / "Ubah janji" (tenant)
open our pages.

**Inbound (Telegram)**: the bot's webhook, `/webhooks/telegram`, checks the
`X-Telegram-Bot-Api-Secret-Token` header (`TELEGRAM_WEBHOOK_SECRET`) with a constant-time compare
before parsing. An update resolves its organization from the chat's stored link (tenant or staff
user) or the one-time code it carries, never from the sender alone.

**Inbound (WhatsApp)** (slice 5): Meta posts events to `/webhooks/whatsapp`, signed with
HMAC-SHA256 of the raw body, keyed by the app secret, in `X-Hub-Signature-256`; the GET
verification challenge compares the verify token in constant time. Verify before parsing. Resolve
the org from the reply context (replied-to message id → `message_log`), the button payload or the
code in the link, never from the phone number alone.

**One shared number.** Every organization sends from the same WhatsApp Business number, so its
quality rating and messaging limit are shared; complaints or volume from one organization can
throttle or block everyone's messages:
- Pace sends per number through the queue, spread reminders over the day, and dedupe per
  recipient. Rate-limit and dedupe per org too, so one org's volume cannot burn the number.
- Message only tenants and staff who expect it, personalize every message, and stop when
  someone asks.
- Write down how to switch to another number on Meta's side. Switching changes the sender
  tenants see, so announce it.
- Watch for `ErrNotConnected`, `ErrRateLimited` and drops in the number's quality or tier, and
  alert an operator.

## Per-organization settings

Decision 65. Display name used in WA templates (org or property name); commission rule, amount
and grace; the three payroll dates; primary + backup payment checker; broken-promise threshold;
move-out-with-arrears rule; expense approval threshold (default Rp1.000.000); owner report day;
bank account and AutoGoPay key. Changes to the money-control settings (expense threshold,
commission, payment checkers) take effect only after the Supervisor approves them. The payment
rules are fixed, not settings: no minimum amount, no fees or interest (see Invariants), and the
tenant sets the promise date. Reminder days and times and the invoice lead time stay fixed at
launch.

## Build order (vertical slices, each with tests)

1. orgs, auth + RBAC (policy engine, built-in roles), properties/units/tenants/leases
2. invoices + manual payments + FIFO allocation + corrections + dashboard
3. payment page + AutoGoPay QRIS + webhook + reconcile
4. partial payments + promises + reminder scheduler
5. WhatsApp messaging (Cloud API, after the PT and Meta verification: approved templates,
   message log, inbound webhook, send pacing)
6. admin check queue + karyawan app
7. payroll (manual payment recording)
8. settings/onboarding
9. distribution (monthly pemegang porsi report; shares per asset and versioned; only
   executes shares already agreed in writing)

## Testing rules

- Never call real payment or WA APIs in tests. Use adapters with fakes and contract tests. The
  Twilio, Telegram and (later) Cloud API adapters are tested against an `httptest` server that checks the request the
  provider expects and replays its real responses and error codes.
- Unit tests use fakes and run on every push. Integration tests carry `//go:build integration`,
  use testcontainers for PostgreSQL and Redis and an injected clock set to Asia/Jakarta, and run
  in CI. Tenant isolation, webhook idempotency, reconcile and cash-book tests are integration tests.
- Table-driven tests with named cases, `t.Parallel()` where cases are independent, `t.Helper()`
  and `t.Cleanup()` in helpers, `package foo_test` for black-box tests of exported APIs, and
  fixtures in `testdata/`.
- CI sets a minimum coverage threshold, aimed at business logic and not at generated code
  (sqlc, oapi-codegen).
- Playwright covers the web app at 1180×820, 1440×900 and 390×844.
- Seed realistic Indonesian sample data (names, addresses, kos/kontrakan/ruko, rupiah amounts).
- Must-have tests: FIFO across invoices, overpayment credit, webhook signature + idempotency,
  reconcile job, promise lifecycle + reminder suppression, tenant isolation,
  payslip math and approval before a payment is recorded, and the authorization matrix
  (default deny, every built-in role against every permission, separation of duties).
