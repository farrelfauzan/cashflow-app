-- +goose Up

-- Payroll, part one (slice 7, decisions 57 to 59): the payroll settings of an organization, its
-- employees, their append-only base pay history, and the append-only history of each lease's
-- collector, which commission (a later PR) reads as of a past moment.

-- Payroll settings, set with cmd/admin until the settings screen (W28). A day of the month is 1
-- to 28, or 0 for the month's last day; payslips are computed on a real day (1 to 28), and the
-- days come in order: computed, then approved at the latest, then paid (decision 57). Commission
-- is a fixed rupiah amount per invoice paid on time (due date plus grace days), counted on full
-- payment or per instalment (decision 58). Expenses above the threshold wait for the
-- Supervisor's approval (decision 60).
ALTER TABLE organization
    ADD COLUMN payroll_compute_day smallint NOT NULL DEFAULT 25
        CONSTRAINT organization_payroll_compute_day CHECK (payroll_compute_day BETWEEN 1 AND 28),
    ADD COLUMN payroll_approve_by_day smallint NOT NULL DEFAULT 27
        CONSTRAINT organization_payroll_approve_by_day CHECK (payroll_approve_by_day BETWEEN 0 AND 28),
    ADD COLUMN payroll_pay_day smallint NOT NULL DEFAULT 0
        CONSTRAINT organization_payroll_pay_day CHECK (payroll_pay_day BETWEEN 0 AND 28),
    ADD COLUMN commission_mode text NOT NULL DEFAULT 'full'
        CONSTRAINT organization_commission_mode CHECK (commission_mode IN ('full', 'installment')),
    ADD COLUMN commission_amount bigint NOT NULL DEFAULT 10000
        CONSTRAINT organization_commission_amount CHECK (commission_amount >= 0),
    ADD COLUMN commission_grace_days smallint NOT NULL DEFAULT 0
        CONSTRAINT organization_commission_grace_days CHECK (commission_grace_days BETWEEN 0 AND 31),
    ADD COLUMN expense_approval_threshold bigint NOT NULL DEFAULT 1000000
        CONSTRAINT organization_expense_approval_threshold CHECK (expense_approval_threshold >= 0),
    -- 0 (the last day) counts as day 31 for the order.
    ADD CONSTRAINT organization_payroll_days_in_order CHECK (
        payroll_compute_day < (CASE WHEN payroll_approve_by_day = 0 THEN 31 ELSE payroll_approve_by_day END)
        AND (CASE WHEN payroll_approve_by_day = 0 THEN 31 ELSE payroll_approve_by_day END)
            <= (CASE WHEN payroll_pay_day = 0 THEN 31 ELSE payroll_pay_day END));

-- A person the organization pays: a member of the app (a karyawan who collects, an admin who is
-- also paid) or someone with no account (a guard). Master data: editable under employee:manage,
-- every edit audited, never deleted (ended_on ends it). The phone is an Indonesian mobile number
-- in E.164, for the payslip. No property means "semua properti". Only an employee linked to a
-- membership can earn commission, and a membership is linked to at most one employee.
CREATE TABLE employee (
    id                       uuid        PRIMARY KEY,
    organization_id          uuid        NOT NULL REFERENCES organization (id),
    name                     text        NOT NULL CONSTRAINT employee_name_not_blank CHECK (btrim(name) <> ''),
    phone                    text        CONSTRAINT employee_phone_e164 CHECK (phone ~ '^\+628[0-9]{8,11}$'),
    job_title                text        NOT NULL DEFAULT '',
    property_id              uuid,
    membership_id            uuid,
    commission_eligible      boolean     NOT NULL DEFAULT false,
    started_on               date        NOT NULL,
    ended_on                 date,
    created_by_staff_user_id uuid        NOT NULL,
    created_at               timestamptz NOT NULL DEFAULT now(),
    updated_at               timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, organization_id),
    CONSTRAINT employee_commission_needs_membership CHECK (NOT commission_eligible OR membership_id IS NOT NULL),
    CONSTRAINT employee_dates_in_order CHECK (ended_on >= started_on),
    FOREIGN KEY (property_id, organization_id) REFERENCES property (id, organization_id),
    FOREIGN KEY (membership_id, organization_id) REFERENCES membership (id, organization_id),
    FOREIGN KEY (organization_id, created_by_staff_user_id) REFERENCES membership (organization_id, staff_user_id)
);
CREATE UNIQUE INDEX employee_membership_unique ON employee (organization_id, membership_id)
    WHERE membership_id IS NOT NULL;
CREATE INDEX employee_name ON employee (organization_id, name, id);

REVOKE DELETE, TRUNCATE ON employee FROM cashflow_app;
CREATE TRIGGER employee_no_delete BEFORE DELETE ON employee
    FOR EACH ROW EXECUTE FUNCTION reject_change();
CREATE TRIGGER employee_no_truncate BEFORE TRUNCATE ON employee
    FOR EACH STATEMENT EXECUTE FUNCTION reject_change();

ALTER TABLE employee ENABLE ROW LEVEL SECURITY;
ALTER TABLE employee FORCE ROW LEVEL SECURITY;
CREATE POLICY employee_org ON employee USING (organization_id = app_org_id());

-- An employee's monthly base pay from effective_from on. Append-only, like unit_price: a change
-- is a new row. The pay in force on a day is the row with the latest effective_from on or before
-- it, and on the same effective_from the latest recorded one (the highest seq).
CREATE TABLE employee_pay (
    id                       uuid        PRIMARY KEY,
    seq                      bigint      GENERATED ALWAYS AS IDENTITY UNIQUE,
    organization_id          uuid        NOT NULL,
    employee_id              uuid        NOT NULL,
    base_pay                 bigint      NOT NULL CHECK (base_pay >= 0 AND base_pay <= 1000000000000),
    effective_from           date        NOT NULL,
    created_by_staff_user_id uuid        NOT NULL,
    created_at               timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (employee_id, organization_id) REFERENCES employee (id, organization_id),
    FOREIGN KEY (organization_id, created_by_staff_user_id) REFERENCES membership (organization_id, staff_user_id)
);
CREATE INDEX employee_pay_lookup ON employee_pay (organization_id, employee_id, effective_from DESC, seq DESC);

REVOKE UPDATE, DELETE, TRUNCATE ON employee_pay FROM cashflow_app;
CREATE TRIGGER employee_pay_append_only BEFORE UPDATE OR DELETE ON employee_pay
    FOR EACH ROW EXECUTE FUNCTION reject_change();
CREATE TRIGGER employee_pay_no_truncate BEFORE TRUNCATE ON employee_pay
    FOR EACH STATEMENT EXECUTE FUNCTION reject_change();

ALTER TABLE employee_pay ENABLE ROW LEVEL SECURITY;
ALTER TABLE employee_pay FORCE ROW LEVEL SECURITY;
CREATE POLICY employee_pay_org ON employee_pay USING (organization_id = app_org_id());

-- Who collected from a lease, and from when: one row each time a lease gets a collector or a
-- different one (NULL is none). The lease row knows only today's collector; commission credits
-- the collector at the moment a payment was recorded (decision 58). Append-only. A trigger on
-- lease writes every row, so every writer (creating or changing a lease, the tenant import, the
-- demo seed) records it in the same transaction.
CREATE TABLE lease_collector_change (
    id                      uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    seq                     bigint      GENERATED ALWAYS AS IDENTITY UNIQUE,
    organization_id         uuid        NOT NULL,
    lease_id                uuid        NOT NULL,
    collector_staff_user_id uuid,
    effective_at            timestamptz NOT NULL DEFAULT now(),
    created_at              timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (lease_id, organization_id) REFERENCES lease (id, organization_id),
    FOREIGN KEY (organization_id, collector_staff_user_id) REFERENCES membership (organization_id, staff_user_id)
);
CREATE INDEX lease_collector_change_lookup
    ON lease_collector_change (organization_id, lease_id, effective_at DESC, seq DESC);

REVOKE UPDATE, DELETE, TRUNCATE ON lease_collector_change FROM cashflow_app;
CREATE TRIGGER lease_collector_change_append_only BEFORE UPDATE OR DELETE ON lease_collector_change
    FOR EACH ROW EXECUTE FUNCTION reject_change();
CREATE TRIGGER lease_collector_change_no_truncate BEFORE TRUNCATE ON lease_collector_change
    FOR EACH STATEMENT EXECUTE FUNCTION reject_change();

-- Every lease so far: its current collector since the lease was created. Written before row-level
-- security is turned on for the new table, which would refuse the migration role's insert.
INSERT INTO lease_collector_change (organization_id, lease_id, collector_staff_user_id, effective_at, created_at)
SELECT organization_id, id, collector_staff_user_id, created_at, created_at
FROM lease
ORDER BY created_at, id;

ALTER TABLE lease_collector_change ENABLE ROW LEVEL SECURITY;
ALTER TABLE lease_collector_change FORCE ROW LEVEL SECURITY;
CREATE POLICY lease_collector_change_org ON lease_collector_change USING (organization_id = app_org_id());

-- Runs as the caller (SECURITY INVOKER): the app role inserts the row inside the organization
-- scope of the lease change, so row-level security checks it like any other insert.
-- +goose StatementBegin
CREATE FUNCTION record_lease_collector_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND NEW.collector_staff_user_id IS NOT DISTINCT FROM OLD.collector_staff_user_id THEN
        RETURN NULL;
    END IF;
    INSERT INTO lease_collector_change (organization_id, lease_id, collector_staff_user_id)
    VALUES (NEW.organization_id, NEW.id, NEW.collector_staff_user_id);
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER lease_collector_history AFTER INSERT OR UPDATE OF collector_staff_user_id ON lease
    FOR EACH ROW EXECUTE FUNCTION record_lease_collector_change();

-- +goose Down
DROP TRIGGER lease_collector_history ON lease;
DROP FUNCTION record_lease_collector_change();
DROP TABLE lease_collector_change;
DROP TABLE employee_pay;
DROP TABLE employee;
ALTER TABLE organization
    DROP CONSTRAINT organization_payroll_days_in_order,
    DROP COLUMN expense_approval_threshold,
    DROP COLUMN commission_grace_days,
    DROP COLUMN commission_amount,
    DROP COLUMN commission_mode,
    DROP COLUMN payroll_pay_day,
    DROP COLUMN payroll_approve_by_day,
    DROP COLUMN payroll_compute_day;
