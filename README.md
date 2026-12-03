# SabuyHor (สบายหอ)

**Apartment management for Thai landlords — rooms, tenants, leases and monthly billing in one dashboard, with bills delivered on LINE and payment slips verified automatically.**

🌐 [sabaihor.com](https://sabaihor.com) · in production since July 2026

| | |
|---|---|
| Buildings managed | 5 |
| Rooms | 207 |
| Bills issued | 721 |
| Tenants connected on LINE | 143 |
| Payment slips auto-verified and settled | **352 of 374 (94%)** — no manual work |

<sub>Figures from the production database, December 2026.</sub>

---

## The problem

Small apartment owners in Thailand run billing on paper, spreadsheets and chat. Every month they read meters, work out each room's bill, send it to tenants one by one on LINE, then scroll through chat history matching bank-transfer screenshots to rooms. Late fees, partial payments and move-outs are tracked by memory.

## What SabuyHor does

**For the owner**
- **Rooms & tenants** — occupancy at a glance, filterable by occupied / booked / moving out / vacant; tenant contact and emergency contact per room.
- **The full tenancy lifecycle** — reservation (with deposit) → move-in bill → monthly bills → move-out settlement, each with its own printable / PDF document.
- **Monthly billing in a few clicks** — utilities from meter readings (typed or pulled from smart meters via an API), per-room rent overrides, extra fees, late penalties, partial payments.
- **Lease contracts** — generated from a template, sent for tenant e-signature through a public link.
- **Finance** — income/expense ledger kept in sync with bill payments; yearly and monthly views.
- **Teams** — owner, co-owner and manager roles per building.

**For the tenant — all inside LINE, no app to install**
- Bills arrive as LINE Flex messages with a payment QR.
- The tenant pays by bank transfer and sends the slip. SabuyHor reads the slip's QR, verifies the transfer with the bank-slip API, checks it went to the owner's account, matches it to the right bill and marks it paid — usually within seconds.
- A Thai-language AI assistant answers billing questions, files maintenance requests (with photos) and handles move-out and due-date requests.

## Architecture

```mermaid
flowchart LR
  Owner([Owner<br/>web dashboard]) -->|HTTPS| Nginx
  Tenant([Tenant<br/>LINE app]) <--> LINE[LINE Messaging API]
  LINE -->|webhook| Nginx
  Nginx --> SPA[React SPA<br/>static, prerendered]
  Nginx --> API[Go API<br/>net/http]
  API --> Mongo[(MongoDB)]
  API -->|push bills / replies| LINE
  API -->|verify slip| EasySlip[Bank-slip<br/>verification API]
  API -->|assistant| LLM[LLM provider<br/>OpenAI-compatible]
  API -->|link codes| SMS[SMS gateway]
  Mongo -.->|every 6h: dump → age-encrypt| B2[(Backblaze B2<br/>tiered retention)]
```

## Tech stack

| Layer | Technology |
|---|---|
| Backend | Go 1.26 (standard-library `net/http` routing), MongoDB Go driver v2, JWT auth |
| Frontend | React 19, TypeScript, Vite, Ant Design 6, Tailwind CSS 4 |
| Documents | jsPDF, pdf-lib, html-to-image — bills, receipts and contracts rendered client-side |
| Messaging | LINE Messaging API (webhooks, Flex messages, push), SMS gateway for room link codes |
| Payments | QR decoding + bank-slip verification API (EasySlip) |
| AI | Provider-agnostic LLM client speaking the OpenAI Chat Completions format — works with OpenAI, Anthropic, Typhoon, Groq or self-hosted Ollama by changing a base URL |
| Ops | Ubuntu VPS, nginx, systemd, scripted deploys; encrypted off-site backups with healthchecks.io monitoring |
| Testing | Go `testing` (unit + Mongo integration), Vitest + Testing Library |

## Engineering notes

A few decisions that matter more than they look:

- **Money is never credited twice.** A slip is identified by its bank transaction reference *and* its QR payload, because the reference is missing whenever the bank API fails before reading it. The duplicate check fails closed — if the database can't answer, the payment is not credited.
- **Concurrent decisions can't clobber each other.** Approving, rejecting or closing a slip is a single conditional update on "still pending", so two staff acting at once get one winner and a clean conflict, never a double notification or an undone approval.
- **Payments only go to the right account.** The receiver on every slip is checked against the building's configured bank account or PromptPay ID; a failure to *load* that configuration is treated as an error to retry, never as "no check needed".
- **Backups the server itself can't destroy.** Dumps are encrypted with a public key before leaving the server and uploaded with a write-only storage key; retention is enforced by bucket lifecycle rules per tier (6-hourly for 60 days, daily, weekly, monthly for a year), and a missed run pages the owner.
- **Bugs get a regression test that fails on the old code.** E.g. a shared form store once carried one room's data into the next room edited; the fix ships with a test that reproduces the original corruption and passes only with the fix in place.

## Project structure

```
backend/
  cmd/server/       entry point — wires repositories, controllers, background workers
  controllers/      HTTP handlers, LINE webhook, slip verifier, AI assistant, workers
  repositories/     MongoDB access, one per collection
  models/           domain types
  helpers/          LINE, LLM, SMS and slip-API clients; auth; validation
  routes/           route table
frontend/
  src/pages/        dashboard, rooms, bills, finance, leases, slip review, LINE users…
  src/components/   modals, print views, bill generator
  src/lib/          typed API clients and pure logic (with unit tests)
legal/              Thai terms, privacy policy, PDPA notices
```

## Running locally

**Backend** (Go 1.26+, MongoDB)

```bash
cd backend
cp .env.example .env     # set DB_URI, JWT_SECRET, etc.
PORT=8081 go run ./cmd/server
```

The frontend dev server proxies `/api` to `127.0.0.1:8081`, so run the backend on that port locally (its default is 8080).

**Frontend** (Node 20.19+, 22.12+ or 24+)

```bash
cd frontend
npm install
npm run dev              # http://localhost:5173, /api proxied to the backend
npm test                 # unit tests
```

Configuration options are documented in [`backend/README.md`](backend/README.md).

---

Built and operated by [@terkrub](https://github.com/terkrub).
