PRAGMA foreign_keys = ON;

CREATE TABLE organizations (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK(kind IN ('robot_company','local_partner','beneficiary','inspection_body')),
    region TEXT NOT NULL,
    created_at INTEGER NOT NULL
);

CREATE TABLE users (
    id TEXT PRIMARY KEY,
    organization_id TEXT NOT NULL REFERENCES organizations(id),
    email TEXT NOT NULL COLLATE NOCASE,
    password_hash BLOB NOT NULL,
    role TEXT NOT NULL,
    region TEXT NOT NULL,
    active INTEGER NOT NULL DEFAULT 1 CHECK(active IN (0,1)),
    created_at INTEGER NOT NULL,
    UNIQUE(organization_id, email)
);

CREATE TABLE sessions (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash BLOB NOT NULL UNIQUE,
    expires_at INTEGER NOT NULL,
    revoked_at INTEGER,
    created_at INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL
);

CREATE TABLE projects (
    id TEXT PRIMARY KEY,
    code TEXT NOT NULL UNIQUE,
    owner_organization_id TEXT NOT NULL REFERENCES organizations(id),
    partner_organization_id TEXT NOT NULL REFERENCES organizations(id),
    beneficiary_organization_id TEXT NOT NULL REFERENCES organizations(id),
    region TEXT NOT NULL,
    contract_stage TEXT NOT NULL,
    status TEXT NOT NULL,
    version INTEGER NOT NULL DEFAULT 1,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE sites (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    country_code TEXT NOT NULL,
    power_ready INTEGER NOT NULL DEFAULT 0 CHECK(power_ready IN (0,1)),
    network_ready INTEGER NOT NULL DEFAULT 0 CHECK(network_ready IN (0,1)),
    safety_ready INTEGER NOT NULL DEFAULT 0 CHECK(safety_ready IN (0,1)),
    version INTEGER NOT NULL DEFAULT 1,
    updated_at INTEGER NOT NULL,
    UNIQUE(project_id, name)
);

CREATE TABLE device_batches (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id),
    site_id TEXT NOT NULL REFERENCES sites(id),
    serial_prefix TEXT NOT NULL,
    quantity INTEGER NOT NULL CHECK(quantity > 0),
    status TEXT NOT NULL,
    customs_reference TEXT,
    arrived_at INTEGER,
    version INTEGER NOT NULL DEFAULT 1,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE(project_id, serial_prefix)
);

CREATE TABLE milestones (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id),
    device_batch_id TEXT REFERENCES device_batches(id),
    kind TEXT NOT NULL,
    status TEXT NOT NULL,
    due_at INTEGER NOT NULL,
    completed_at INTEGER,
    version INTEGER NOT NULL DEFAULT 1,
    UNIQUE(project_id, device_batch_id, kind)
);

CREATE TABLE inventory_items (
    id TEXT PRIMARY KEY,
    owner_organization_id TEXT NOT NULL REFERENCES organizations(id),
    region TEXT NOT NULL,
    sku TEXT NOT NULL,
    total_quantity INTEGER NOT NULL CHECK(total_quantity >= 0),
    reserved_quantity INTEGER NOT NULL DEFAULT 0 CHECK(reserved_quantity >= 0),
    version INTEGER NOT NULL DEFAULT 1,
    updated_at INTEGER NOT NULL,
    UNIQUE(owner_organization_id, region, sku),
    CHECK(reserved_quantity <= total_quantity)
);

CREATE TABLE resource_reservations (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id),
    inventory_item_id TEXT NOT NULL REFERENCES inventory_items(id),
    quantity INTEGER NOT NULL CHECK(quantity > 0),
    status TEXT NOT NULL,
    version INTEGER NOT NULL DEFAULT 1,
    expires_at INTEGER NOT NULL,
    created_at INTEGER NOT NULL
);

CREATE TABLE engineer_assignments (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id),
    engineer_user_id TEXT NOT NULL REFERENCES users(id),
    region TEXT NOT NULL,
    starts_at INTEGER NOT NULL,
    ends_at INTEGER NOT NULL,
    status TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    CHECK(ends_at > starts_at)
);

CREATE TABLE training_sessions (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id),
    site_id TEXT NOT NULL REFERENCES sites(id),
    trainer_user_id TEXT NOT NULL REFERENCES users(id),
    capacity INTEGER NOT NULL CHECK(capacity > 0),
    enrolled INTEGER NOT NULL DEFAULT 0 CHECK(enrolled >= 0),
    status TEXT NOT NULL,
    starts_at INTEGER NOT NULL,
    version INTEGER NOT NULL DEFAULT 1,
    CHECK(enrolled <= capacity)
);

CREATE TABLE training_enrollments (
    id TEXT PRIMARY KEY,
    training_session_id TEXT NOT NULL REFERENCES training_sessions(id) ON DELETE CASCADE,
    participant_user_id TEXT NOT NULL REFERENCES users(id),
    status TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    UNIQUE(training_session_id, participant_user_id)
);

CREATE TABLE acceptances (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id),
    device_batch_id TEXT NOT NULL REFERENCES device_batches(id),
    inspector_user_id TEXT NOT NULL REFERENCES users(id),
    phase TEXT NOT NULL,
    conclusion TEXT NOT NULL,
    evidence_reference TEXT NOT NULL,
    version INTEGER NOT NULL DEFAULT 1,
    created_at INTEGER NOT NULL,
    UNIQUE(device_batch_id, phase)
);

CREATE TABLE maintenance_cases (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id),
    device_batch_id TEXT NOT NULL REFERENCES device_batches(id),
    opened_by_user_id TEXT NOT NULL REFERENCES users(id),
    severity TEXT NOT NULL,
    status TEXT NOT NULL,
    resolution TEXT,
    version INTEGER NOT NULL DEFAULT 1,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE outbox_jobs (
    id TEXT PRIMARY KEY,
    project_id TEXT REFERENCES projects(id),
    kind TEXT NOT NULL,
    payload BLOB NOT NULL,
    status TEXT NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0,
    available_at INTEGER NOT NULL,
    lease_owner TEXT,
    lease_until INTEGER,
    last_error TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE idempotency_keys (
    organization_id TEXT NOT NULL REFERENCES organizations(id),
    method TEXT NOT NULL,
    path TEXT NOT NULL,
    key TEXT NOT NULL,
    request_hash BLOB NOT NULL,
    status_code INTEGER NOT NULL,
    response_body BLOB NOT NULL,
    expires_at INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY(organization_id, method, path, key)
);

CREATE TABLE audit_events (
    id TEXT PRIMARY KEY,
    organization_id TEXT NOT NULL REFERENCES organizations(id),
    actor_user_id TEXT REFERENCES users(id),
    request_id TEXT NOT NULL,
    action TEXT NOT NULL,
    object_type TEXT NOT NULL,
    object_id TEXT NOT NULL,
    outcome TEXT NOT NULL,
    detail BLOB NOT NULL,
    created_at INTEGER NOT NULL
);
