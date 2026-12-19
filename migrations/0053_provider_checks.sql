-- An old backlog on one provider must not force a scan of other providers.
CREATE INDEX IF NOT EXISTS resource_links_provider_due
    ON resource_links(provider,check_due_at,id)
    WHERE status='active';
