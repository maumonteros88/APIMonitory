-- +goose Up
-- The quiet window is stored as minutes since local midnight (0-1439), a pair
-- that is either fully null or fully set. Minutes keep the value free of any
-- timezone semantics: the server's timezone is applied when it is evaluated.
-- down_alert_sent_at marks that a down alert was announced for the current
-- outage, so the recovery alert is sent if and only if the outage was.
alter table monitors
    add column alerts_quiet_from smallint,
    add column alerts_quiet_to smallint,
    add column down_alert_sent_at timestamptz,
    add constraint monitors_alerts_quiet_check check (
        (alerts_quiet_from is null and alerts_quiet_to is null)
        or (alerts_quiet_from is not null
            and alerts_quiet_to is not null
            and alerts_quiet_from between 0 and 1439
            and alerts_quiet_to between 0 and 1439
            and alerts_quiet_from <> alerts_quiet_to)
    );

-- Outages already announced before this deploy must not be announced again.
update monitors
set down_alert_sent_at = now()
where status = 'down' and environment = 'prod' and alerts_enabled;

-- +goose Down
alter table monitors
    drop constraint monitors_alerts_quiet_check,
    drop column down_alert_sent_at,
    drop column alerts_quiet_to,
    drop column alerts_quiet_from;
