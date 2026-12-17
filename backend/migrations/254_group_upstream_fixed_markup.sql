ALTER TABLE groups
    ADD COLUMN upstream_pricing_fixed_markup NUMERIC(10,4),
    ADD CONSTRAINT groups_upstream_fixed_markup_valid CHECK (upstream_pricing_fixed_markup >= 0 AND upstream_pricing_fixed_markup <= 999999.9999);

CREATE FUNCTION group_upstream_sale_rate(account_rate NUMERIC, account_extra JSONB, markup_factor NUMERIC, fixed_markup NUMERIC)
RETURNS NUMERIC LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT round(CASE WHEN fixed_markup IS NULL THEN base_rate * markup_factor ELSE base_rate + fixed_markup END, 4)
    FROM (
        SELECT CASE
            WHEN account_extra #>> '{upstream_billing_probe,data,billing_scope}' = 'token'
                AND jsonb_typeof(account_extra #> '{upstream_billing_probe,data,resolved_rate_multiplier}') = 'number'
            THEN CASE
                WHEN (account_extra #>> '{upstream_billing_probe,data,resolved_rate_multiplier}')::numeric >= 0
                THEN (account_extra #>> '{upstream_billing_probe,data,resolved_rate_multiplier}')::numeric
                ELSE account_rate
            END
            ELSE account_rate
        END AS base_rate
    ) AS source;
$$;

CREATE OR REPLACE FUNCTION apply_group_upstream_pricing()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
DECLARE
    sale_rate NUMERIC;
BEGIN
    IF NEW.upstream_pricing_account_id = 0 OR NEW.deleted_at IS NOT NULL THEN
        RETURN NEW;
    END IF;

    SELECT group_upstream_sale_rate(a.rate_multiplier, a.extra, NEW.upstream_pricing_multiplier, NEW.upstream_pricing_fixed_markup)
    INTO sale_rate
    FROM accounts a
    JOIN account_groups ag ON ag.account_id = a.id AND ag.group_id = NEW.id
    WHERE a.id = NEW.upstream_pricing_account_id AND a.deleted_at IS NULL
        AND a.type = 'apikey' AND (a.platform = NEW.platform OR NEW.platform = 'composite');

    IF sale_rate BETWEEN 0.0001 AND 999999.9999 THEN
        NEW.rate_multiplier := sale_rate;
    ELSE
        NEW.rate_multiplier := OLD.rate_multiplier;
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER trg_groups_apply_upstream_pricing ON groups;
CREATE TRIGGER trg_groups_apply_upstream_pricing
BEFORE UPDATE OF rate_multiplier, upstream_pricing_account_id, upstream_pricing_multiplier, upstream_pricing_fixed_markup, platform ON groups
FOR EACH ROW EXECUTE FUNCTION apply_group_upstream_pricing();

CREATE OR REPLACE FUNCTION refresh_groups_after_account_rate_change()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    UPDATE groups g
    SET rate_multiplier = group_upstream_sale_rate(NEW.rate_multiplier, NEW.extra, g.upstream_pricing_multiplier, g.upstream_pricing_fixed_markup),
        updated_at = NOW()
    WHERE g.upstream_pricing_account_id = NEW.id AND g.deleted_at IS NULL
        AND (g.platform = NEW.platform OR g.platform = 'composite')
        AND group_upstream_sale_rate(NEW.rate_multiplier, NEW.extra, g.upstream_pricing_multiplier, g.upstream_pricing_fixed_markup) BETWEEN 0.0001 AND 999999.9999
        AND g.rate_multiplier IS DISTINCT FROM group_upstream_sale_rate(NEW.rate_multiplier, NEW.extra, g.upstream_pricing_multiplier, g.upstream_pricing_fixed_markup)
        AND EXISTS (SELECT 1 FROM account_groups ag WHERE ag.group_id = g.id AND ag.account_id = NEW.id);
    RETURN NEW;
END;
$$;

DROP TRIGGER trg_accounts_refresh_group_upstream_pricing ON accounts;
CREATE TRIGGER trg_accounts_refresh_group_upstream_pricing
AFTER UPDATE OF rate_multiplier, extra ON accounts
FOR EACH ROW WHEN (
    NEW.type = 'apikey' AND NEW.deleted_at IS NULL AND (
        OLD.rate_multiplier IS DISTINCT FROM NEW.rate_multiplier
        OR OLD.extra #> '{upstream_billing_probe,data}' IS DISTINCT FROM NEW.extra #> '{upstream_billing_probe,data}'
    )
)
EXECUTE FUNCTION refresh_groups_after_account_rate_change();

-- Reprice existing managed groups, including accounts that only enabled probe collection.
UPDATE groups SET rate_multiplier = rate_multiplier, updated_at = NOW()
WHERE upstream_pricing_account_id > 0 AND deleted_at IS NULL;
