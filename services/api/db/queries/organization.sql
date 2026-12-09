-- name: CreateOrganization :one
INSERT INTO organization (id, name, display_name)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetOrganization :one
SELECT * FROM organization WHERE id = $1;

-- name: GetBrokenPromiseThreshold :one
SELECT broken_promise_threshold FROM organization WHERE id = @id;

-- name: SetBrokenPromiseThreshold :execrows
UPDATE organization SET broken_promise_threshold = @threshold WHERE id = @id;

-- name: GetPayrollSettings :one
-- The payroll and expense settings (decisions 57, 58 and 60).
SELECT payroll_compute_day, payroll_approve_by_day, payroll_pay_day, commission_mode,
       commission_amount, commission_grace_days, expense_approval_threshold
FROM organization WHERE id = @id;

-- name: SetPayrollSettings :execrows
UPDATE organization SET payroll_compute_day = @compute_day, payroll_approve_by_day = @approve_by_day,
       payroll_pay_day = @pay_day, commission_mode = @commission_mode,
       commission_amount = @commission_amount, commission_grace_days = @commission_grace_days
WHERE id = @id;

-- name: SetExpenseApprovalThreshold :execrows
UPDATE organization SET expense_approval_threshold = @threshold WHERE id = @id;
