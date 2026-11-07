ALTER TABLE dubbing_memory_retries DROP CONSTRAINT dubbing_memory_retries_reason_check;
ALTER TABLE dubbing_memory_retries ADD CONSTRAINT dubbing_memory_retries_reason_check CHECK (reason IN ('memory_below_threshold','capacity_wait_timeout'));
ALTER TABLE dubbing_memory_waits ADD COLUMN reason text NOT NULL DEFAULT 'memory_below_threshold' CHECK (reason IN ('memory_below_threshold','capacity_wait_timeout'));
ALTER TABLE dubbing_memory_waits ADD COLUMN last_error text NOT NULL DEFAULT '';
ALTER TABLE dubbing_operations ADD COLUMN reconcile_error text NOT NULL DEFAULT '';
ALTER TABLE dubbing_operations ADD COLUMN next_reconcile_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE dubbing_units ADD COLUMN next_ack_attempt_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE dubbing_units ADD COLUMN ack_error text NOT NULL DEFAULT '';
ALTER TABLE dubbing_operations ADD COLUMN cancel_requested boolean NOT NULL DEFAULT false;
