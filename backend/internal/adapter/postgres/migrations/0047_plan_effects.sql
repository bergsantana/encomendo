-- 0047: what the plan does to ads and campaigns (ADR 0049 sections 9 and
-- 12, C13). When a store's plan stops including Anúncios or Campanhas de
-- WhatsApp (a downgrade, the trial's end on Básico) or the store becomes
-- unpaid, the worker pauses its running ads at Meta and cancels its
-- campaigns, and the screens say why.
--
--   - ads.paused_for is why the system paused an ad (domain/ads.PauseCause):
--     plan or store_suspended; null for an ad the system did not pause. It
--     is set only on an ad in review (Meta's review goes on, and the poll
--     pauses it once approved), active (the moment between Meta's approval
--     and the poll reading its PAUSED campaign) or paused, exactly the
--     statuses domain/ads' pausable lists, so ads_paused_for_status holds
--     the same rule as Restore. Every move that leaves those statuses or
--     resumes the ad clears it. encomendo_app updates it like status
--     (0035's column grants). It is audited: an ad in review changes only
--     here when the system holds it, and the entry says why.
--   - campaigns.cancel_reason also takes plan and store_suspended
--     (domain/campaigns.CancelPlan, CancelStoreSuspended). Both are the
--     system's, so campaigns_cancelled (0039) still lets only staff carry
--     cancelled_by.
--
-- Down drops the column with its checks and grant, and narrows
-- cancel_reason back; a campaign the system cancelled for the plan or a
-- suspension becomes stalled, the system's own catch-all cancel (its doc
-- says "whatever held it (an issue, a suspended store)").

-- +goose Up

ALTER TABLE ads ADD COLUMN paused_for text
    CONSTRAINT ads_paused_for_check CHECK (paused_for IN ('plan', 'store_suspended'));
ALTER TABLE ads ADD CONSTRAINT ads_paused_for_status
    CHECK (paused_for IS NULL OR status IN ('in_review', 'active', 'paused'));
GRANT UPDATE (paused_for) ON ads TO encomendo_app;

-- 0039 left the column check unnamed; Postgres named it
-- campaigns_cancel_reason_check.
ALTER TABLE campaigns DROP CONSTRAINT campaigns_cancel_reason_check;
ALTER TABLE campaigns ADD CONSTRAINT campaigns_cancel_reason_check
    CHECK (cancel_reason IN ('staff', 'whatsapp_disconnected', 'template_disabled', 'stalled', 'plan', 'store_suspended'));

-- +goose Down

-- Rows the older check cannot hold go first. The owner is bound by FORCE
-- RLS and campaigns has no policy for it, so lift it per statement (inside
-- goose's transaction), as 0017's Down does. The audit trigger is off for
-- the rewrite: it is no store's change, and audit_row would record it with
-- no actor.
ALTER TABLE campaigns NO FORCE ROW LEVEL SECURITY;
ALTER TABLE campaigns DISABLE TRIGGER campaigns_audit_update;
UPDATE campaigns SET cancel_reason = 'stalled' WHERE cancel_reason IN ('plan', 'store_suspended');
ALTER TABLE campaigns ENABLE TRIGGER campaigns_audit_update;
ALTER TABLE campaigns FORCE ROW LEVEL SECURITY;
ALTER TABLE campaigns DROP CONSTRAINT campaigns_cancel_reason_check;
ALTER TABLE campaigns ADD CONSTRAINT campaigns_cancel_reason_check
    CHECK (cancel_reason IN ('staff', 'whatsapp_disconnected', 'template_disabled', 'stalled'));

REVOKE UPDATE (paused_for) ON ads FROM encomendo_app;
ALTER TABLE ads DROP CONSTRAINT ads_paused_for_status;
ALTER TABLE ads DROP COLUMN paused_for;
