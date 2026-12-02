-- +goose Up
alter table monitors add column expected_status integer;

-- +goose Down
alter table monitors drop column expected_status;
