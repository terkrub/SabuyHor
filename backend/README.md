# SabaiHor Backend

Go HTTP API for the SabaiHor apartment management app, using MongoDB for storage.

## Requirements

- Go **1.26+** (module declares `go 1.26`, `toolchain go1.26.2`)
- MongoDB reachable via `DB_URI`

## Configuration

Copy `.env.example` to `.env` and set values:

```bash
cp .env.example .env
```

| Variable        | Required | Description                                              |
| --------------- | -------- | -------------------------------------------------------- |
| `DB_URI`        | yes      | MongoDB connection string                                |
| `DB_NAME`       | no       | Database name (default `SabaiHor`)                       |
| `PORT`          | no       | HTTP port (default `8080`)                               |
| `JWT_SECRET`    | prod     | JWT signing secret (required when `ENV=production`)      |
| `JWT_TTL_HOURS` | no       | Token TTL in hours (default `24`)                        |
| `CORS_ORIGIN`   | no       | Allowed CORS origin (default `*`)                        |
| `STARTER_CREDITS` | no     | Credits granted on user registration (default `100`)     |

## Run

```bash
go run ./cmd/server
```

Build a static binary:

```bash
go build -o bin/server ./cmd/server
./bin/server
```

## Layout

```
backend/
├── cmd/server/main.go       # entry point, wires everything
├── config/                  # env loading
├── controllers/             # HTTP handlers
├── database/                # MongoDB connection
├── helpers/                 # response, password, jwt, validator
├── middleware/              # CORS, auth
├── models/                  # MongoDB/bson structs + DTOs
├── repositories/            # MongoDB data access
└── routes/                  # route wiring
```

## Data model (SaaS, owner-scoped)

- `users` — one document per account. Holds `credits` (SaaS balance) and `role`.
- `apartments` — each owned by a single user via `owner_id`. **Every query is
  filtered by `owner_id` from the JWT** so a user only sees their own data.
- `credit_transactions` — audit log of topups, charges, refunds, bonuses.

Indexes created automatically:

- `users.email` — unique
- `apartments.(owner_id, created_at desc)`
- `credit_transactions.(user_id, created_at desc)`

## Endpoints

| Method | Path                         | Auth | Description                                          |
| ------ | ---------------------------- | ---- | ---------------------------------------------------- |
| GET    | `/api/health`                | no   | Service health + build info                          |
| GET    | `/api/hello`                 | no   | Friendly hello (Thai)                                |
| POST   | `/api/auth/register`         | no   | Create user, grants `STARTER_CREDITS`, returns token |
| POST   | `/api/auth/login`            | no   | Authenticate, returns `{token, user}`                |
| GET    | `/api/auth/me`               | yes  | Current user profile (includes credits)              |
| GET    | `/api/apartments`            | yes  | List apartments owned by current user                |
| POST   | `/api/apartments`            | yes  | Create an apartment (owned by current user)          |
| GET    | `/api/apartments/{id}`       | yes  | Get one apartment (must be owner)                    |
| PUT    | `/api/apartments/{id}`       | yes  | Update an owned apartment                            |
| DELETE | `/api/apartments/{id}`       | yes  | Delete an owned apartment                            |
| GET    | `/api/credits`               | yes  | Current credit balance                               |
| GET    | `/api/credits/transactions`  | yes  | Credit history (newest first, `?limit=` up to 200)   |
| POST   | `/api/credits/topup`         | yes  | Dev stub — adds credits (replace with payment hook)  |

### Request bodies

```jsonc
// POST /api/auth/register
{ "fullName": "สมชาย ใจดี", "email": "somchai@example.com", "password": "secret123" }

// POST /api/auth/login
{ "email": "somchai@example.com", "password": "secret123" }

// POST /api/apartments
{ "name": "สบายหอ ลาดพร้าว", "address": "กรุงเทพฯ", "description": "...", "totalRooms": 20 }

// PUT /api/apartments/{id}  — all fields optional, only provided ones update
{ "name": "ชื่อใหม่", "totalRooms": 25 }

// POST /api/credits/topup
{ "amount": 100, "reason": "promo" }
```

### Auth response

```json
{
  "token": "<jwt>",
  "user": {
    "id": "...",
    "fullName": "...",
    "email": "...",
    "role": "owner",
    "credits": 100
  }
}
```

## Tenant isolation

All owner-scoped endpoints use `helpers.CurrentUserID(ctx)` to resolve the
caller from the JWT and pass it into repository queries as `owner_id`. There is
no endpoint that returns apartments by id without the ownership check.
