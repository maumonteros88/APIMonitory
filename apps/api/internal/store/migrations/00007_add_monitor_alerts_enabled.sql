-- +goose Up
alter table monitors add column alerts_enabled boolean not null default true;

-- +goose Down
alter table monitors drop column alerts_enabled;
