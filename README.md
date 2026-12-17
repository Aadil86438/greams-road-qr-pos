# Fruit Shop on Greams Road — QR Ordering, KDS, Cashier POS & SaaS Suite

A full-stack, real-time synchronized restaurant ordering and operations platform inspired by **Fruit Shop on Greams Road, Chennai**. Built with **Go 1.22+ (`net/http` ServeMux, `database/sql` + `pgx/v5/stdlib`, `gorilla/websocket`)**, **PostgreSQL**, and **Vue 3 (`<script setup>`, Composition API, Vite, Tailwind CSS, Lucide Icons)**.

---

## Prerequisites

- **Go**: `1.22` or newer (tested on `go1.24.6`)
- **Node.js & npm**: Node `20+` / `22+`
- **PostgreSQL**: Installed and running locally (`localhost:5432`, tested on PostgreSQL `17.0`)

---

## PostgreSQL Setup & Automatic Bootstrap

The Go backend performs automatic database initialization at startup:

1. Connects to PostgreSQL's maintenance database (`DB_MAINTENANCE_DB=postgres`).
2. Checks whether `fruitshop_saas` exists; creates it automatically if missing (requires the configured PostgreSQL user to have `CREATEDB` / superuser privileges; `CREATE DATABASE` runs outside any transaction).
3. Connects to `fruitshop_saas` with connection pooling.
4. Executes versioned, idempotent SQL migrations from `backend/migrations/`.
5. Seeds the Greams Road organisation, flagship branch, 3 demo tables (with cryptographically random QR tokens), demo staff accounts (when `DEMO_MODE=true`), modifier groups, and the 20-item Greams Road menu idempotently.
6. Starts the HTTP + WebSocket server only after initialization succeeds.

---

## Environment Configuration

### Backend (`backend/.env`)

Copy `backend/.env.example` to `backend/.env` and set your PostgreSQL password (`DB_PASSWORD`):

```env
APP_ENV=development
PORT=8080
DEMO_MODE=true
ALLOWED_ORIGINS=http://localhost:5173,http://127.0.0.1:5173
FRONTEND_BASE_URL=http://localhost:5173

DB_HOST=localhost
DB_PORT=5432
DB_USER=postgres
DB_PASSWORD=your_postgres_password
DB_NAME=fruitshop_saas
DB_MAINTENANCE_DB=postgres
DB_SSLMODE=disable
DB_MAX_OPEN_CONNS=25
DB_MAX_IDLE_CONNS=10

DB_NAME_TEST=fruitshop_saas_test
SESSION_SECRET=replace-with-random-secret
COOKIE_SECURE=false
DEMO_PAYMENT_PIN=1101
```

> Never commit `.env` files or hardcode database passwords in source files.

### Frontend (`frontend/.env`)

Optional (`frontend/.env.example` provided). By default, Vite proxies `/api` and `/ws` to `http://localhost:8080` so cookies and WebSockets operate on a single origin in development.

---

## Startup Instructions

### 1. Start the Backend (`http://localhost:8080`)

```bash
cd backend
go mod tidy
go run .
```

> Always run `go run .` from inside `backend/` because the backend spans multiple Go source files.

### 2. Start the Frontend (`http://localhost:5173`)

```bash
cd frontend
npm install
npm run dev
```

Open `http://localhost:5173/` to view the **Demonstration Launcher**.

---

## Application Routes

| Route | Purpose | Primary Device |
|---|---|---|
| `/` | Demonstration Launcher with live health check & generated table QR codes | Desktop |
| `/t/:tableToken` | Customer QR Ordering, Cart, Order Tracker, Bill & Demo Payment | Mobile (320px–430px+) |
| `/kitchen` | Kitchen Display System (KDS) with timers, modifiers & audio bell | Tablet / Monitor |
| `/counter` | Cashier & Floor POS, Walk-in Orders, Cash Collection & Turnover | Desktop / Tablet |
| `/admin` | Menu, Tables/QR, Staff RBAC, Branch Settings, Reports & Audit Logs | Desktop / Tablet / Mobile |

---

## Demo Credentials

### Demo Table PINs

- **Table 1 · Courtyard**: `1111`
- **Table 2 · Window Alcove**: `2222`
- **Table 3 · Verandah**: `3333`

### Simulated Demo Payment PIN

- **Demo Payment PIN**: `1101` (validates on backend; entering any other 4-digit PIN demonstrates declined attempt persistence and retry/cash fallback without marking the bill paid).

### Demo Staff Quick Sign-In (`DEMO_MODE=true`)

Available directly on `/kitchen`, `/counter`, and `/admin` when `DEMO_MODE=true`:

- `admin` — `ADMIN` (Full administration, staff roles, menu, settings, audit logs)
- `manager` — `MANAGER` (Menu, tables, reports, force-close overrides)
- `cashier` — `CASHIER` (Floor grid, walk-in orders, cash settlement, item cancel, turnover)
- `kitchen` — `KITCHEN` (KDS tickets: `NEW → PREPARING → READY`)
- `waiter` — `WAITER` (Floor grid, walk-in orders, mark `SERVED`, table turnover)

---

## Running Tests

### Backend Go Tests

```bash
cd backend
go test -v ./...
```

> Note: The full end-to-end integration test (`TestEndToEnd_QR_SessionRecovery_Orders_Payment_And_Turnover`) runs against `DB_NAME_TEST` (`fruitshop_saas_test`) when `DB_PASSWORD` / PostgreSQL credentials are configured in `backend/.env` or environment variables. On Windows, `-race` requires CGO (`CGO_ENABLED=1` with gcc).

### Frontend Production Build

```bash
cd frontend
npm run build
```

---

## Architecture & Limitations

### Real-Time Outbox & Single-Instance WebSocket Hub

- Mutations write events to PostgreSQL `outbox_events` inside the same database transaction as the business change and notify the in-process `WSHub` (`backend/ws.go`) only after commit.
- **Limitation**: `WSHub` is an in-process Go hub suitable for single-instance deployment. Multi-instance horizontal scaling requires implementing the `EventBroker` interface (`backend/ws.go`) backed by Redis Pub/Sub or NATS.

### Replacing the Simulated Payment Gateway

- Online payment verification is isolated behind the `PaymentGateway` interface in `backend/payments.go` (`DemoSimulatorGateway`).
- In production (`APP_ENV=production` or `DEMO_MODE=false`), `DemoSimulatorGateway` refuses simulated settlements.
- To integrate a real payment provider (e.g., Razorpay / PayU / Stripe), implement `PaymentGateway` with signed webhook/order verification while leaving cart, order, billing, kitchen, cashier, and reporting logic untouched.

### Production Staff Authentication Boundary

- Demo quick sign-in (`/api/staff/demo-login`) is strictly gated on `DEMO_MODE=true`.
- Production deployments should wire an external OIDC/SAML or bcrypt-backed credential verifier into the `IdentityProvider` boundary in `backend/auth.go`.
