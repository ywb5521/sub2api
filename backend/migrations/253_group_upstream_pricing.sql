ALTER TABLE groups
    ADD COLUMN upstream_pricing_account_id BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN upstream_pricing_multiplier NUMERIC(10,4) NOT NULL DEFAULT 1,
    ADD CONSTRAINT groups_upstream_pricing_valid CHECK (
        upstream_pricing_account_id >= 0 AND upstream_pricing_multiplier >= 1
    );

CREATE INDEX idx_groups_upstream_pricing_account
    ON groups (upstream_pricing_account_id)
    WHERE upstream_pricing_account_id > 0 AND deleted_at IS NULL;

CREATE FUNCTION apply_group_upstream_pricing()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
DECLARE
    sale_rate NUMERIC;
BEGIN
    IF NEW.upstream_pricing_account_id = 0 OR NEW.deleted_at IS NOT NULL THEN
        RETURN NEW;
    END IF;

    SELECT round(a.rate_multiplier * NEW.upstream_pricing_multiplier, 4)
    INTO sale_rate
    FROM accounts a
    JOIN account_groups ag ON ag.account_id = a.id AND ag.group_id = NEW.id
    WHERE a.id = NEW.upstream_pricing_account_id AND a.deleted_at IS NULL
        AND a.type = 'apikey' AND (a.platform = NEW.platform OR NEW.platform = 'composite');

    IF sale_rate > 0 AND sale_rate <= 999999.9999 THEN
        NEW.rate_multiplier := sale_rate;
    ELSE
        NEW.rate_multiplier := OLD.rate_multiplier;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_groups_apply_upstream_pricing
BEFORE UPDATE OF rate_multiplier, upstream_pricing_account_id, upstream_pricing_multiplier, platform ON groups
FOR EACH ROW EXECUTE FUNCTION apply_group_upstream_pricing();

-- The group rate change is committed with the account rate. The existing group
-- auth-cache trigger publishes invalidations when the sale rate changes.
CREATE FUNCTION refresh_groups_after_account_rate_change()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    UPDATE groups g
    SET rate_multiplier = round(NEW.rate_multiplier * g.upstream_pricing_multiplier, 4),
        updated_at = NOW()
    WHERE g.upstream_pricing_account_id = NEW.id AND g.deleted_at IS NULL
        AND (g.platform = NEW.platform OR g.platform = 'composite')
        AND round(NEW.rate_multiplier * g.upstream_pricing_multiplier, 4) BETWEEN 0.0001 AND 999999.9999
        AND g.rate_multiplier IS DISTINCT FROM round(NEW.rate_multiplier * g.upstream_pricing_multiplier, 4)
        AND EXISTS (SELECT 1 FROM account_groups ag WHERE ag.group_id = g.id AND ag.account_id = NEW.id);
    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_accounts_refresh_group_upstream_pricing
AFTER UPDATE OF rate_multiplier ON accounts
FOR EACH ROW WHEN (
    NEW.rate_multiplier > 0 AND NEW.type = 'apikey' AND NEW.deleted_at IS NULL
)
EXECUTE FUNCTION refresh_groups_after_account_rate_change();
