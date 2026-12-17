-- 001_initial_schema.sql
-- Multi-tenant SaaS-ready schema for Fruit Shop on Greams Road

CREATE TABLE IF NOT EXISTS schema_migrations (
    version VARCHAR(64) PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS organisations (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(200) NOT NULL,
    slug VARCHAR(100) NOT NULL UNIQUE,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS branches (
    id BIGSERIAL PRIMARY KEY,
    organisation_id BIGINT NOT NULL REFERENCES organisations(id),
    name VARCHAR(200) NOT NULL,
    code VARCHAR(50) NOT NULL,
    address TEXT NOT NULL DEFAULT '',
    phone VARCHAR(50) NOT NULL DEFAULT '',
    email VARCHAR(150) NOT NULL DEFAULT '',
    opening_hours VARCHAR(200) NOT NULL DEFAULT '09:00 AM - 11:00 PM',
    timezone VARCHAR(64) NOT NULL DEFAULT 'Asia/Kolkata',
    currency VARCHAR(10) NOT NULL DEFAULT 'INR',
    currency_symbol VARCHAR(10) NOT NULL DEFAULT '₹',
    tax_rate_bps INT NOT NULL DEFAULT 500 CHECK (tax_rate_bps >= 0 AND tax_rate_bps <= 5000),
    service_charge_bps INT NOT NULL DEFAULT 0 CHECK (service_charge_bps >= 0 AND service_charge_bps <= 3000),
    discount_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    session_inactivity_minutes INT NOT NULL DEFAULT 90 CHECK (session_inactivity_minutes >= 5),
    order_seq BIGINT NOT NULL DEFAULT 100,
    bill_seq BIGINT NOT NULL DEFAULT 100,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (organisation_id, code)
);
CREATE INDEX IF NOT EXISTS idx_branches_org ON branches(organisation_id);

CREATE TABLE IF NOT EXISTS users (
    id BIGSERIAL PRIMARY KEY,
    organisation_id BIGINT NOT NULL REFERENCES organisations(id),
    branch_id BIGINT NOT NULL REFERENCES branches(id),
    username VARCHAR(100) NOT NULL,
    full_name VARCHAR(150) NOT NULL,
    role VARCHAR(32) NOT NULL CHECK (role IN ('ADMIN','MANAGER','CASHIER','KITCHEN','WAITER')),
    external_subject VARCHAR(255) NOT NULL DEFAULT '',
    is_demo_account BOOLEAN NOT NULL DEFAULT FALSE,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (branch_id, username)
);
CREATE INDEX IF NOT EXISTS idx_users_branch_role ON users(branch_id, role);

CREATE TABLE IF NOT EXISTS staff_sessions (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    organisation_id BIGINT NOT NULL REFERENCES organisations(id),
    branch_id BIGINT NOT NULL REFERENCES branches(id),
    token_hash VARCHAR(128) NOT NULL UNIQUE,
    csrf_token VARCHAR(128) NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_staff_sessions_user ON staff_sessions(user_id);

CREATE TABLE IF NOT EXISTS restaurant_tables (
    id BIGSERIAL PRIMARY KEY,
    organisation_id BIGINT NOT NULL REFERENCES organisations(id),
    branch_id BIGINT NOT NULL REFERENCES branches(id),
    table_number INT NOT NULL,
    label VARCHAR(100) NOT NULL,
    capacity INT NOT NULL DEFAULT 4 CHECK (capacity > 0),
    qr_token VARCHAR(128) NOT NULL UNIQUE,
    pin_code VARCHAR(16) NOT NULL,
    is_demo_pin BOOLEAN NOT NULL DEFAULT TRUE,
    physical_status VARCHAR(32) NOT NULL DEFAULT 'AVAILABLE' CHECK (physical_status IN ('AVAILABLE','NEEDS_CLEANING','OUT_OF_SERVICE')),
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (branch_id, table_number)
);
CREATE INDEX IF NOT EXISTS idx_tables_branch ON restaurant_tables(branch_id);

CREATE TABLE IF NOT EXISTS menu_categories (
    id BIGSERIAL PRIMARY KEY,
    organisation_id BIGINT NOT NULL REFERENCES organisations(id),
    branch_id BIGINT NOT NULL REFERENCES branches(id),
    name VARCHAR(150) NOT NULL,
    slug VARCHAR(150) NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    sort_order INT NOT NULL DEFAULT 0,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (branch_id, slug)
);
CREATE INDEX IF NOT EXISTS idx_categories_branch_sort ON menu_categories(branch_id, sort_order);

CREATE TABLE IF NOT EXISTS menu_items (
    id BIGSERIAL PRIMARY KEY,
    organisation_id BIGINT NOT NULL REFERENCES organisations(id),
    branch_id BIGINT NOT NULL REFERENCES branches(id),
    category_id BIGINT NOT NULL REFERENCES menu_categories(id),
    name VARCHAR(200) NOT NULL,
    slug VARCHAR(200) NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    price_paise BIGINT NOT NULL CHECK (price_paise >= 0),
    tax_rate_bps INT CHECK (tax_rate_bps IS NULL OR (tax_rate_bps >= 0 AND tax_rate_bps <= 5000)),
    prep_time_minutes INT NOT NULL DEFAULT 8 CHECK (prep_time_minutes > 0),
    is_veg BOOLEAN NOT NULL DEFAULT TRUE,
    is_available BOOLEAN NOT NULL DEFAULT TRUE,
    stock_qty INT CHECK (stock_qty IS NULL OR stock_qty >= 0),
    image_url TEXT NOT NULL DEFAULT '',
    sort_order INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (branch_id, slug)
);
CREATE INDEX IF NOT EXISTS idx_menu_items_branch_cat ON menu_items(branch_id, category_id);

CREATE TABLE IF NOT EXISTS modifier_groups (
    id BIGSERIAL PRIMARY KEY,
    organisation_id BIGINT NOT NULL REFERENCES organisations(id),
    branch_id BIGINT NOT NULL REFERENCES branches(id),
    name VARCHAR(150) NOT NULL,
    selection_type VARCHAR(20) NOT NULL DEFAULT 'MULTIPLE' CHECK (selection_type IN ('SINGLE','MULTIPLE')),
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (branch_id, name)
);

CREATE TABLE IF NOT EXISTS modifiers (
    id BIGSERIAL PRIMARY KEY,
    organisation_id BIGINT NOT NULL REFERENCES organisations(id),
    branch_id BIGINT NOT NULL REFERENCES branches(id),
    group_id BIGINT NOT NULL REFERENCES modifier_groups(id) ON DELETE CASCADE,
    name VARCHAR(150) NOT NULL,
    price_delta_paise BIGINT NOT NULL DEFAULT 0 CHECK (price_delta_paise >= 0),
    is_available BOOLEAN NOT NULL DEFAULT TRUE,
    sort_order INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (group_id, name)
);
CREATE INDEX IF NOT EXISTS idx_modifiers_group ON modifiers(group_id);

CREATE TABLE IF NOT EXISTS menu_item_modifier_groups (
    menu_item_id BIGINT NOT NULL REFERENCES menu_items(id) ON DELETE CASCADE,
    modifier_group_id BIGINT NOT NULL REFERENCES modifier_groups(id) ON DELETE CASCADE,
    PRIMARY KEY (menu_item_id, modifier_group_id)
);

CREATE TABLE IF NOT EXISTS table_sessions (
    id BIGSERIAL PRIMARY KEY,
    organisation_id BIGINT NOT NULL REFERENCES organisations(id),
    branch_id BIGINT NOT NULL REFERENCES branches(id),
    table_id BIGINT NOT NULL REFERENCES restaurant_tables(id),
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE','CHECKOUT_LOCKED','PAID','CLOSED','ABANDONED')),
    started_by_type VARCHAR(32) NOT NULL DEFAULT 'CUSTOMER' CHECK (started_by_type IN ('CUSTOMER','STAFF')),
    started_by_user_id BIGINT REFERENCES users(id),
    order_rounds_count INT NOT NULL DEFAULT 0,
    version BIGINT NOT NULL DEFAULT 1,
    last_activity_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    closed_at TIMESTAMPTZ,
    closed_reason TEXT NOT NULL DEFAULT '',
    closed_by_user_id BIGINT REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_table_sessions_active
    ON table_sessions(table_id)
    WHERE status IN ('ACTIVE','CHECKOUT_LOCKED','PAID');
CREATE INDEX IF NOT EXISTS idx_table_sessions_branch_status ON table_sessions(branch_id, status);

CREATE TABLE IF NOT EXISTS session_devices (
    id BIGSERIAL PRIMARY KEY,
    session_id BIGINT NOT NULL REFERENCES table_sessions(id) ON DELETE CASCADE,
    token_hash VARCHAR(128) NOT NULL UNIQUE,
    device_label VARCHAR(150) NOT NULL DEFAULT 'Customer Phone',
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    revoked_at TIMESTAMPTZ,
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_session_devices_active
    ON session_devices(session_id)
    WHERE is_active = TRUE;

CREATE TABLE IF NOT EXISTS pin_attempts (
    id BIGSERIAL PRIMARY KEY,
    scope VARCHAR(32) NOT NULL,
    scope_key VARCHAR(128) NOT NULL,
    failed_count INT NOT NULL DEFAULT 0,
    locked_until TIMESTAMPTZ,
    last_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (scope, scope_key)
);

CREATE TABLE IF NOT EXISTS carts (
    id BIGSERIAL PRIMARY KEY,
    organisation_id BIGINT NOT NULL REFERENCES organisations(id),
    branch_id BIGINT NOT NULL REFERENCES branches(id),
    session_id BIGINT NOT NULL REFERENCES table_sessions(id) ON DELETE CASCADE,
    status VARCHAR(32) NOT NULL DEFAULT 'OPEN' CHECK (status IN ('OPEN','LOCKED','SUBMITTED','DISCARDED')),
    version BIGINT NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_carts_active_session
    ON carts(session_id)
    WHERE status IN ('OPEN','LOCKED');

CREATE TABLE IF NOT EXISTS cart_items (
    id BIGSERIAL PRIMARY KEY,
    cart_id BIGINT NOT NULL REFERENCES carts(id) ON DELETE CASCADE,
    menu_item_id BIGINT NOT NULL REFERENCES menu_items(id),
    quantity INT NOT NULL CHECK (quantity > 0),
    modifier_ids BIGINT[] NOT NULL DEFAULT '{}',
    special_instructions TEXT NOT NULL DEFAULT '',
    unit_price_paise BIGINT NOT NULL,
    modifiers_total_paise BIGINT NOT NULL DEFAULT 0,
    line_total_paise BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_cart_items_cart ON cart_items(cart_id);

CREATE TABLE IF NOT EXISTS orders (
    id BIGSERIAL PRIMARY KEY,
    organisation_id BIGINT NOT NULL REFERENCES organisations(id),
    branch_id BIGINT NOT NULL REFERENCES branches(id),
    table_id BIGINT NOT NULL REFERENCES restaurant_tables(id),
    session_id BIGINT NOT NULL REFERENCES table_sessions(id),
    order_number BIGINT NOT NULL,
    round_number INT NOT NULL,
    source VARCHAR(32) NOT NULL DEFAULT 'QR' CHECK (source IN ('QR','WALK_IN')),
    created_by_user_id BIGINT REFERENCES users(id),
    status VARCHAR(32) NOT NULL DEFAULT 'NEW' CHECK (status IN ('NEW','PREPARING','READY','SERVED','CANCELLED')),
    subtotal_paise BIGINT NOT NULL DEFAULT 0,
    tax_paise BIGINT NOT NULL DEFAULT 0,
    total_paise BIGINT NOT NULL DEFAULT 0,
    cancel_reason TEXT NOT NULL DEFAULT '',
    cancelled_by_user_id BIGINT REFERENCES users(id),
    preparing_at TIMESTAMPTZ,
    ready_at TIMESTAMPTZ,
    served_at TIMESTAMPTZ,
    cancelled_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (branch_id, order_number)
);
CREATE INDEX IF NOT EXISTS idx_orders_branch_status ON orders(branch_id, status);
CREATE INDEX IF NOT EXISTS idx_orders_session ON orders(session_id);
CREATE INDEX IF NOT EXISTS idx_orders_branch_created ON orders(branch_id, created_at DESC);

CREATE TABLE IF NOT EXISTS order_items (
    id BIGSERIAL PRIMARY KEY,
    order_id BIGINT NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    menu_item_id BIGINT NOT NULL REFERENCES menu_items(id),
    item_name_snapshot VARCHAR(200) NOT NULL,
    category_name_snapshot VARCHAR(150) NOT NULL,
    is_veg_snapshot BOOLEAN NOT NULL DEFAULT TRUE,
    unit_price_paise BIGINT NOT NULL,
    modifiers_total_paise BIGINT NOT NULL DEFAULT 0,
    quantity INT NOT NULL CHECK (quantity > 0),
    tax_rate_bps INT NOT NULL,
    line_subtotal_paise BIGINT NOT NULL,
    line_tax_paise BIGINT NOT NULL,
    line_total_paise BIGINT NOT NULL,
    special_instructions TEXT NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE','CANCELLED')),
    cancel_reason TEXT NOT NULL DEFAULT '',
    cancelled_by_user_id BIGINT REFERENCES users(id),
    cancelled_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_order_items_order ON order_items(order_id);

CREATE TABLE IF NOT EXISTS order_item_modifiers (
    id BIGSERIAL PRIMARY KEY,
    order_item_id BIGINT NOT NULL REFERENCES order_items(id) ON DELETE CASCADE,
    modifier_id BIGINT NOT NULL REFERENCES modifiers(id),
    modifier_name_snapshot VARCHAR(150) NOT NULL,
    price_delta_paise BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_order_item_modifiers_item ON order_item_modifiers(order_item_id);

CREATE TABLE IF NOT EXISTS bills (
    id BIGSERIAL PRIMARY KEY,
    organisation_id BIGINT NOT NULL REFERENCES organisations(id),
    branch_id BIGINT NOT NULL REFERENCES branches(id),
    table_id BIGINT NOT NULL REFERENCES restaurant_tables(id),
    session_id BIGINT NOT NULL REFERENCES table_sessions(id),
    bill_number BIGINT NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'GENERATED' CHECK (status IN ('GENERATED','AWAITING_CASH','PAYMENT_PENDING','PAID','VOIDED','REFUNDED')),
    subtotal_paise BIGINT NOT NULL,
    discount_paise BIGINT NOT NULL DEFAULT 0,
    service_charge_paise BIGINT NOT NULL DEFAULT 0,
    tax_paise BIGINT NOT NULL,
    grand_total_paise BIGINT NOT NULL,
    paid_method VARCHAR(32) NOT NULL DEFAULT '',
    paid_reference VARCHAR(128) NOT NULL DEFAULT '',
    paid_at TIMESTAMPTZ,
    cashier_user_id BIGINT REFERENCES users(id),
    void_reason TEXT NOT NULL DEFAULT '',
    voided_at TIMESTAMPTZ,
    version BIGINT NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (branch_id, bill_number)
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_bills_active_session
    ON bills(session_id)
    WHERE status IN ('GENERATED','AWAITING_CASH','PAYMENT_PENDING','PAID');
CREATE INDEX IF NOT EXISTS idx_bills_branch_status ON bills(branch_id, status);
CREATE INDEX IF NOT EXISTS idx_bills_branch_created ON bills(branch_id, created_at DESC);

CREATE TABLE IF NOT EXISTS bill_items (
    id BIGSERIAL PRIMARY KEY,
    bill_id BIGINT NOT NULL REFERENCES bills(id) ON DELETE CASCADE,
    order_id BIGINT NOT NULL REFERENCES orders(id),
    order_item_id BIGINT NOT NULL REFERENCES order_items(id),
    item_name_snapshot VARCHAR(200) NOT NULL,
    modifiers_summary TEXT NOT NULL DEFAULT '',
    quantity INT NOT NULL,
    unit_price_paise BIGINT NOT NULL,
    modifiers_total_paise BIGINT NOT NULL DEFAULT 0,
    tax_rate_bps INT NOT NULL,
    line_subtotal_paise BIGINT NOT NULL,
    line_tax_paise BIGINT NOT NULL,
    line_total_paise BIGINT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_bill_items_bill ON bill_items(bill_id);

CREATE TABLE IF NOT EXISTS payment_attempts (
    id BIGSERIAL PRIMARY KEY,
    organisation_id BIGINT NOT NULL REFERENCES organisations(id),
    branch_id BIGINT NOT NULL REFERENCES branches(id),
    bill_id BIGINT NOT NULL REFERENCES bills(id),
    session_id BIGINT NOT NULL REFERENCES table_sessions(id),
    method VARCHAR(32) NOT NULL,
    provider VARCHAR(64) NOT NULL DEFAULT 'DEMO_SIMULATOR',
    status VARCHAR(32) NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING','SUCCEEDED','FAILED','TIMED_OUT','CANCELLED','REFUNDED')),
    amount_paise BIGINT NOT NULL,
    transaction_ref VARCHAR(64) UNIQUE,
    failure_reason TEXT NOT NULL DEFAULT '',
    idempotency_key VARCHAR(128) NOT NULL DEFAULT '',
    is_simulated BOOLEAN NOT NULL DEFAULT TRUE,
    initiated_by_user_id BIGINT REFERENCES users(id),
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_payment_succeeded_bill
    ON payment_attempts(bill_id)
    WHERE status = 'SUCCEEDED';
CREATE INDEX IF NOT EXISTS idx_payment_attempts_bill ON payment_attempts(bill_id);

CREATE TABLE IF NOT EXISTS refunds (
    id BIGSERIAL PRIMARY KEY,
    organisation_id BIGINT NOT NULL REFERENCES organisations(id),
    branch_id BIGINT NOT NULL REFERENCES branches(id),
    bill_id BIGINT NOT NULL REFERENCES bills(id),
    payment_attempt_id BIGINT NOT NULL REFERENCES payment_attempts(id),
    amount_paise BIGINT NOT NULL CHECK (amount_paise > 0),
    reason TEXT NOT NULL,
    refunded_by_user_id BIGINT NOT NULL REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS idempotency_records (
    id BIGSERIAL PRIMARY KEY,
    scope_key VARCHAR(255) NOT NULL,
    idempotency_key VARCHAR(255) NOT NULL,
    request_hash VARCHAR(128) NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'PROCESSING' CHECK (status IN ('PROCESSING','COMPLETED')),
    response_code INT NOT NULL DEFAULT 0,
    response_body JSONB,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (scope_key, idempotency_key)
);
CREATE INDEX IF NOT EXISTS idx_idempotency_expires ON idempotency_records(expires_at);

CREATE TABLE IF NOT EXISTS audit_logs (
    id BIGSERIAL PRIMARY KEY,
    organisation_id BIGINT NOT NULL REFERENCES organisations(id),
    branch_id BIGINT NOT NULL REFERENCES branches(id),
    actor_type VARCHAR(32) NOT NULL,
    actor_user_id BIGINT REFERENCES users(id),
    actor_session_id BIGINT REFERENCES table_sessions(id),
    action_type VARCHAR(64) NOT NULL,
    entity_type VARCHAR(64) NOT NULL,
    entity_id BIGINT,
    reason TEXT NOT NULL DEFAULT '',
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_audit_logs_branch_created ON audit_logs(branch_id, created_at DESC);

CREATE TABLE IF NOT EXISTS outbox_events (
    id BIGSERIAL PRIMARY KEY,
    organisation_id BIGINT NOT NULL REFERENCES organisations(id),
    branch_id BIGINT NOT NULL REFERENCES branches(id),
    session_id BIGINT,
    channel VARCHAR(64) NOT NULL,
    event_type VARCHAR(64) NOT NULL,
    payload JSONB NOT NULL,
    published_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_outbox_unpublished ON outbox_events(id) WHERE published_at IS NULL;
