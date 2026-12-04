-- One account per upstream user. Earlier builds could store several (a
-- contribution next to an operator login, or duplicates imported from Node.js).
-- Keep a usable account first (active and not known to be invalid), so an
-- expired login never wins over a working cookie; then the operator's, then a
-- verified one, then the most recently updated.

CREATE TEMP TABLE duplicate_accounts AS
SELECT id, keep_id, fm_priority FROM (
  SELECT id, fm_priority, FIRST_VALUE(id) OVER (
    PARTITION BY platform, upstream_user_id
    ORDER BY (active = 1 AND valid IS NOT 0) DESC, source = 'admin' DESC, valid IS 1 DESC, updated_at DESC, id
  ) AS keep_id
  FROM accounts WHERE upstream_user_id <> ''
) WHERE id <> keep_id;

DELETE FROM accounts WHERE id IN (SELECT id FROM duplicate_accounts);

-- A removed duplicate's FM priority moves to the account that stays, if eligible.
UPDATE accounts SET fm_priority = 1
WHERE id IN (SELECT keep_id FROM duplicate_accounts WHERE fm_priority = 1) AND active = 1 AND valid IS NOT 0;

DROP TABLE duplicate_accounts;

DROP INDEX accounts_upstream_user;
CREATE UNIQUE INDEX accounts_upstream_user ON accounts (platform, upstream_user_id) WHERE upstream_user_id <> '';
