-- +goose Up

-- Payroll, part two (slice 7, decision 59): kasbon (an advance on pay) with its repayments, and
-- the overtime, bonus and other deductions ("potongan lain") an admin enters for a month. All of
-- them are money rows and append-only (privileges revoked and a trigger): a wrong adjustment is
-- voided by a row in payroll_adjustment_void, never changed or deleted. The payslip (a later PR)
-- reads them as of its computation's moment.

-- An advance the organization gave an employee, repaid by an agreed instalment per payday
-- (deducted from the payslip, never taking take-home pay below zero) or early in cash. What is
-- left to repay is the amount minus its repayments, never stored. No cap in the app (decision 59).
CREATE TABLE kasbon (
    id                        uuid        PRIMARY KEY,
    seq                       bigint      GENERATED ALWAYS AS IDENTITY UNIQUE,
    organization_id           uuid        NOT NULL,
    employee_id               uuid        NOT NULL,
    amount                    bigint      NOT NULL
        CONSTRAINT kasbon_amount CHECK (amount > 0 AND amount <= 1000000000000),
    -- Rupiah deducted per payday; the last one takes what is left.
    installment               bigint      NOT NULL
        CONSTRAINT kasbon_installment CHECK (installment > 0 AND installment <= amount),
    given_on                  date        NOT NULL,
    method                    text        NOT NULL CONSTRAINT kasbon_method CHECK (method IN ('cash', 'transfer')),
    note                      text        CONSTRAINT kasbon_note_length CHECK (char_length(note) <= 500),
    -- Made by the client once per form; the same one again records nothing new.
    request_id                uuid        NOT NULL,
    recorded_by_staff_user_id uuid        NOT NULL,
    created_at                timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT kasbon_request UNIQUE (organization_id, request_id),
    UNIQUE (id, organization_id),
    FOREIGN KEY (employee_id, organization_id) REFERENCES employee (id, organization_id),
    FOREIGN KEY (organization_id, recorded_by_staff_user_id) REFERENCES membership (organization_id, staff_user_id)
);
CREATE INDEX kasbon_employee ON kasbon (organization_id, employee_id, given_on, seq);

REVOKE UPDATE, DELETE, TRUNCATE ON kasbon FROM cashflow_app;
CREATE TRIGGER kasbon_append_only BEFORE UPDATE OR DELETE ON kasbon
    FOR EACH ROW EXECUTE FUNCTION reject_change();
CREATE TRIGGER kasbon_no_truncate BEFORE TRUNCATE ON kasbon
    FOR EACH STATEMENT EXECUTE FUNCTION reject_change();

ALTER TABLE kasbon ENABLE ROW LEVEL SECURITY;
ALTER TABLE kasbon FORCE ROW LEVEL SECURITY;
CREATE POLICY kasbon_org ON kasbon USING (organization_id = app_org_id());

-- Money paid back on a kasbon: in cash before payday (kind cash, recorded by an admin), or by a
-- payslip deduction (kind payslip), written when that payslip's payroll payment is recorded, so an
-- unpaid payslip never reduces a kasbon. payslip_id gets its foreign key with the payslip table.
-- The repayments of a kasbon never add up to more than its amount (the trigger below).
CREATE TABLE kasbon_repayment (
    id                        uuid        PRIMARY KEY,
    seq                       bigint      GENERATED ALWAYS AS IDENTITY UNIQUE,
    organization_id           uuid        NOT NULL,
    kasbon_id                 uuid        NOT NULL,
    amount                    bigint      NOT NULL CONSTRAINT kasbon_repayment_amount CHECK (amount > 0),
    kind                      text        NOT NULL CONSTRAINT kasbon_repayment_kind CHECK (kind IN ('cash', 'payslip')),
    payslip_id                uuid,
    received_on               date        NOT NULL,
    note                      text        CONSTRAINT kasbon_repayment_note_length CHECK (char_length(note) <= 500),
    -- A cash repayment is made by a form, so it carries the form's request id.
    request_id                uuid,
    recorded_by_staff_user_id uuid        NOT NULL,
    created_at                timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT kasbon_repayment_source CHECK ((kind = 'payslip') = (payslip_id IS NOT NULL)),
    CONSTRAINT kasbon_repayment_cash_request CHECK (kind <> 'cash' OR request_id IS NOT NULL),
    CONSTRAINT kasbon_repayment_request UNIQUE (organization_id, request_id),
    CONSTRAINT kasbon_repayment_payslip_once UNIQUE (kasbon_id, payslip_id),
    FOREIGN KEY (kasbon_id, organization_id) REFERENCES kasbon (id, organization_id),
    FOREIGN KEY (organization_id, recorded_by_staff_user_id) REFERENCES membership (organization_id, staff_user_id)
);
CREATE INDEX kasbon_repayment_kasbon ON kasbon_repayment (organization_id, kasbon_id, received_on, seq);

REVOKE UPDATE, DELETE, TRUNCATE ON kasbon_repayment FROM cashflow_app;
CREATE TRIGGER kasbon_repayment_append_only BEFORE UPDATE OR DELETE ON kasbon_repayment
    FOR EACH ROW EXECUTE FUNCTION reject_change();
CREATE TRIGGER kasbon_repayment_no_truncate BEFORE TRUNCATE ON kasbon_repayment
    FOR EACH STATEMENT EXECUTE FUNCTION reject_change();

ALTER TABLE kasbon_repayment ENABLE ROW LEVEL SECURITY;
ALTER TABLE kasbon_repayment FORCE ROW LEVEL SECURITY;
CREATE POLICY kasbon_repayment_org ON kasbon_repayment USING (organization_id = app_org_id());

-- A repayment never takes a kasbon below zero, whoever writes it. It first locks the kasbon's
-- employee (the row the payroll service locks too), so two repayments of the same employee's
-- kasbon run one after the other, and each sum below sees the rows committed before it (each
-- statement of a volatile function takes a new snapshot under READ COMMITTED, which every writer
-- must keep: under REPEATABLE READ the sum misses a repayment committed while it waited). Runs as
-- the caller: row-level security applies as for any other read.
-- +goose StatementBegin
CREATE FUNCTION kasbon_repayment_within_amount() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    lent   bigint;
    repaid bigint;
BEGIN
    PERFORM 1 FROM employee
    WHERE organization_id = NEW.organization_id
      AND id = (SELECT employee_id FROM kasbon WHERE organization_id = NEW.organization_id AND id = NEW.kasbon_id)
    FOR NO KEY UPDATE;

    SELECT amount INTO lent FROM kasbon WHERE organization_id = NEW.organization_id AND id = NEW.kasbon_id;
    SELECT coalesce(sum(amount), 0) INTO repaid FROM kasbon_repayment
    WHERE organization_id = NEW.organization_id AND kasbon_id = NEW.kasbon_id;

    IF lent IS NOT NULL AND repaid + NEW.amount > lent THEN
        RAISE EXCEPTION 'kasbon repayment above what is left'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'kasbon_repayment_within_amount';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER kasbon_repayment_within_amount BEFORE INSERT ON kasbon_repayment
    FOR EACH ROW EXECUTE FUNCTION kasbon_repayment_within_amount();

-- Overtime, bonus or another deduction ("potongan lain") of an employee for a month (the first day
-- of the month), as an amount with a note: no hours or rates (decision 59). The amount is always
-- positive; the kind says which way it goes on the payslip.
CREATE TABLE payroll_adjustment (
    id                       uuid        PRIMARY KEY,
    seq                      bigint      GENERATED ALWAYS AS IDENTITY UNIQUE,
    organization_id          uuid        NOT NULL,
    employee_id              uuid        NOT NULL,
    month                    date        NOT NULL
        CONSTRAINT payroll_adjustment_month CHECK (extract(day FROM month) = 1),
    kind                     text        NOT NULL
        CONSTRAINT payroll_adjustment_kind CHECK (kind IN ('overtime', 'bonus', 'deduction')),
    amount                   bigint      NOT NULL
        CONSTRAINT payroll_adjustment_amount CHECK (amount > 0 AND amount <= 1000000000000),
    note                     text        NOT NULL
        CONSTRAINT payroll_adjustment_note CHECK (btrim(note) <> '' AND char_length(note) <= 500),
    request_id               uuid        NOT NULL,
    created_by_staff_user_id uuid        NOT NULL,
    created_at               timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT payroll_adjustment_request UNIQUE (organization_id, request_id),
    UNIQUE (id, organization_id),
    FOREIGN KEY (employee_id, organization_id) REFERENCES employee (id, organization_id),
    FOREIGN KEY (organization_id, created_by_staff_user_id) REFERENCES membership (organization_id, staff_user_id)
);
CREATE INDEX payroll_adjustment_month ON payroll_adjustment (organization_id, employee_id, month, seq);

REVOKE UPDATE, DELETE, TRUNCATE ON payroll_adjustment FROM cashflow_app;
CREATE TRIGGER payroll_adjustment_append_only BEFORE UPDATE OR DELETE ON payroll_adjustment
    FOR EACH ROW EXECUTE FUNCTION reject_change();
CREATE TRIGGER payroll_adjustment_no_truncate BEFORE TRUNCATE ON payroll_adjustment
    FOR EACH STATEMENT EXECUTE FUNCTION reject_change();

ALTER TABLE payroll_adjustment ENABLE ROW LEVEL SECURITY;
ALTER TABLE payroll_adjustment FORCE ROW LEVEL SECURITY;
CREATE POLICY payroll_adjustment_org ON payroll_adjustment USING (organization_id = app_org_id());

-- A wrong adjustment is voided, with a reason, at most once (the primary key). A voided one no
-- longer counts on a payslip computed after the void.
CREATE TABLE payroll_adjustment_void (
    adjustment_id           uuid        PRIMARY KEY,
    organization_id         uuid        NOT NULL,
    reason                  text        NOT NULL
        CONSTRAINT payroll_adjustment_void_reason CHECK (btrim(reason) <> '' AND char_length(reason) <= 500),
    voided_by_staff_user_id uuid        NOT NULL,
    created_at              timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (adjustment_id, organization_id) REFERENCES payroll_adjustment (id, organization_id),
    FOREIGN KEY (organization_id, voided_by_staff_user_id) REFERENCES membership (organization_id, staff_user_id)
);

REVOKE UPDATE, DELETE, TRUNCATE ON payroll_adjustment_void FROM cashflow_app;
CREATE TRIGGER payroll_adjustment_void_append_only BEFORE UPDATE OR DELETE ON payroll_adjustment_void
    FOR EACH ROW EXECUTE FUNCTION reject_change();
CREATE TRIGGER payroll_adjustment_void_no_truncate BEFORE TRUNCATE ON payroll_adjustment_void
    FOR EACH STATEMENT EXECUTE FUNCTION reject_change();

ALTER TABLE payroll_adjustment_void ENABLE ROW LEVEL SECURITY;
ALTER TABLE payroll_adjustment_void FORCE ROW LEVEL SECURITY;
CREATE POLICY payroll_adjustment_void_org ON payroll_adjustment_void USING (organization_id = app_org_id());

-- +goose Down
DROP TABLE payroll_adjustment_void;
DROP TABLE payroll_adjustment;
DROP TRIGGER kasbon_repayment_within_amount ON kasbon_repayment;
DROP FUNCTION kasbon_repayment_within_amount();
DROP TABLE kasbon_repayment;
DROP TABLE kasbon;
