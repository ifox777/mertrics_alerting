-- +goose Up
CREATE TABLE processed_reports (
    report_id TEXT PRIMARY KEY
);

-- +goose Down
DROP TABLE processed_reports;