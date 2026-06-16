CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

CREATE TABLE IF NOT EXISTS proxies (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    provider VARCHAR(255) NOT NULL,
    provider_ref VARCHAR(255) NOT NULL,
    username VARCHAR(255) NOT NULL,
    password VARCHAR(255) NOT NULL,
    proxy_address VARCHAR(255) NOT NULL,
    port INTEGER NOT NULL,
    country_code VARCHAR(10),
    city_name VARCHAR(255),
    in_use BOOLEAN NOT NULL DEFAULT false,
    lease_id UUID,
    lease_expires_at TIMESTAMP WITH TIME ZONE,
    last_used_at TIMESTAMP WITH TIME ZONE,
    pending_delete BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE,
    UNIQUE(provider, provider_ref)
);

CREATE INDEX idx_proxies_lease_selection ON proxies (pending_delete, in_use, country_code, last_used_at);
CREATE INDEX idx_proxies_lease_id ON proxies (lease_id);
CREATE INDEX idx_proxies_lease_expires_at ON proxies (lease_expires_at);
