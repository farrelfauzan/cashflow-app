-- Runs in an organization scope (store.WithOrgTx). employee_pay, lease_collector_change, kasbon,
-- kasbon_repayment, payroll_adjustment and payroll_adjustment_void are append-only: there is no
-- UPDATE or DELETE on them here, and a trigger rejects them. employee rows are updated (master
-- data) but never deleted.

-- name: ListEmployeePage :many
-- One page of the organization's employees matching the filters. An employee has ended when
-- ended_on is before today (Asia/Jakarta). CountEmployeePage has the same WHERE: change both
-- together.
WITH ee AS (
    SELECT e.id, e.name, e.phone, e.job_title, e.property_id, p.name AS property_name,
           e.membership_id, su.name AS member_name, e.commission_eligible, e.started_on, e.ended_on,
           e.created_at, e.updated_at,
           CASE WHEN e.phone LIKE '+62%' THEN '0' || substr(e.phone, 4) ELSE e.phone END AS national_phone,
           (e.ended_on IS NOT NULL AND e.ended_on < @today::date) AS ended
    FROM employee e
    LEFT JOIN property p ON p.organization_id = e.organization_id AND p.id = e.property_id
    LEFT JOIN membership m ON m.organization_id = e.organization_id AND m.id = e.membership_id
    LEFT JOIN staff_user su ON su.id = m.staff_user_id
    WHERE e.organization_id = @organization_id
)
SELECT ee.id, ee.name, ee.phone, ee.job_title, ee.property_id, ee.property_name, ee.membership_id,
       ee.member_name, ee.commission_eligible, ee.started_on, ee.ended_on, ee.created_at, ee.updated_at
FROM ee
WHERE (sqlc.narg('q')::text IS NULL
       OR ee.name ILIKE sqlc.narg('q')
       OR ee.job_title ILIKE sqlc.narg('q')
       OR ee.national_phone LIKE sqlc.narg('phone_national')::text
       OR ee.national_phone LIKE sqlc.narg('phone_digits')::text)
  AND (sqlc.narg('property_id')::uuid IS NULL OR ee.property_id = sqlc.narg('property_id'))
  AND (sqlc.narg('status')::text IS NULL
       OR (sqlc.narg('status') = 'active' AND NOT ee.ended)
       OR (sqlc.narg('status') = 'ended' AND ee.ended))
ORDER BY CASE WHEN @sort::text = 'name' THEN ee.name END,
         CASE WHEN @sort::text = '-name' THEN ee.name END DESC,
         CASE WHEN @sort::text = 'startedOn' THEN ee.started_on END,
         CASE WHEN @sort::text = '-startedOn' THEN ee.started_on END DESC,
         ee.id
LIMIT @page_limit OFFSET @page_offset;

-- name: CountEmployeePage :one
-- Every employee ListEmployeePage would return on any page: keep the WHERE the same.
WITH ee AS (
    SELECT e.id, e.name, e.job_title, e.property_id,
           CASE WHEN e.phone LIKE '+62%' THEN '0' || substr(e.phone, 4) ELSE e.phone END AS national_phone,
           (e.ended_on IS NOT NULL AND e.ended_on < @today::date) AS ended
    FROM employee e
    WHERE e.organization_id = @organization_id
)
SELECT count(*)
FROM ee
WHERE (sqlc.narg('q')::text IS NULL
       OR ee.name ILIKE sqlc.narg('q')
       OR ee.job_title ILIKE sqlc.narg('q')
       OR ee.national_phone LIKE sqlc.narg('phone_national')::text
       OR ee.national_phone LIKE sqlc.narg('phone_digits')::text)
  AND (sqlc.narg('property_id')::uuid IS NULL OR ee.property_id = sqlc.narg('property_id'))
  AND (sqlc.narg('status')::text IS NULL
       OR (sqlc.narg('status') = 'active' AND NOT ee.ended)
       OR (sqlc.narg('status') = 'ended' AND ee.ended));

-- name: GetEmployee :one
-- One employee with its property's name and its member's name.
SELECT e.id, e.name, e.phone, e.job_title, e.property_id, p.name AS property_name,
       e.membership_id, su.name AS member_name, e.commission_eligible, e.started_on, e.ended_on,
       e.created_at, e.updated_at
FROM employee e
LEFT JOIN property p ON p.organization_id = e.organization_id AND p.id = e.property_id
LEFT JOIN membership m ON m.organization_id = e.organization_id AND m.id = e.membership_id
LEFT JOIN staff_user su ON su.id = m.staff_user_id
WHERE e.organization_id = @organization_id AND e.id = @id;

-- name: LockEmployee :one
-- Locks the employee row for the rest of the transaction, so a concurrent edit or new pay row
-- waits and then sees the committed row. FOR NO KEY UPDATE: inserting a pay row takes FOR KEY
-- SHARE on the employee through its foreign key, which this does not block.
SELECT id, started_on, ended_on, membership_id FROM employee
WHERE organization_id = @organization_id AND id = @id
FOR NO KEY UPDATE;

-- name: InsertEmployee :exec
INSERT INTO employee (id, organization_id, name, phone, job_title, property_id, membership_id,
                      commission_eligible, started_on, created_by_staff_user_id)
VALUES (@id, @organization_id, @name, @phone, @job_title, @property_id, @membership_id,
        @commission_eligible, @started_on, @created_by_staff_user_id);

-- name: UpdateEmployee :execrows
-- Everything but started_on, which never changes. NULL ended_on clears it.
UPDATE employee SET name = @name, phone = @phone, job_title = @job_title, property_id = @property_id,
       membership_id = @membership_id, commission_eligible = @commission_eligible, ended_on = @ended_on,
       updated_at = now()
WHERE organization_id = @organization_id AND id = @id;

-- name: EmployeePropertyExists :one
SELECT EXISTS (SELECT 1 FROM property WHERE organization_id = @organization_id AND id = @id);

-- name: EmployeeMembershipStatus :one
-- The status of a membership of the organization (active or disabled); no row when there is none.
SELECT status FROM membership WHERE organization_id = @organization_id AND id = @id;

-- name: InsertEmployeePay :one
INSERT INTO employee_pay (id, organization_id, employee_id, base_pay, effective_from, created_by_staff_user_id)
VALUES (@id, @organization_id, @employee_id, @base_pay, @effective_from, @created_by_staff_user_id)
RETURNING id, base_pay, effective_from, created_at;

-- name: ListEmployeePay :many
-- An employee's whole pay history, the latest effective date first and, on the same date, the
-- latest recorded first, with the name of the member who recorded each row.
SELECT ep.id, ep.base_pay, ep.effective_from, ep.created_at, su.name AS created_by_name
FROM employee_pay ep
LEFT JOIN staff_user su ON su.id = ep.created_by_staff_user_id
WHERE ep.organization_id = @organization_id AND ep.employee_id = @employee_id
ORDER BY ep.effective_from DESC, ep.seq DESC;

-- name: GetEmployeePayInForce :one
-- The base pay of an employee in force on a day: the row with the latest effective date on or
-- before it, the latest recorded one on the same date. No row before the first.
SELECT base_pay FROM employee_pay
WHERE organization_id = @organization_id AND employee_id = @employee_id AND effective_from <= @day::date
ORDER BY effective_from DESC, seq DESC
LIMIT 1;

-- name: ListEmployeePayInForce :many
-- For each of the employees, the base pay in force on a day (see GetEmployeePayInForce). An
-- employee without one has no row.
SELECT DISTINCT ON (employee_id) employee_id, base_pay
FROM employee_pay
WHERE organization_id = @organization_id AND employee_id = ANY(@employee_ids::uuid[]) AND effective_from <= @day::date
ORDER BY employee_id, effective_from DESC, seq DESC;

-- name: ListEmployeeOutstandingKasbon :many
-- For each of the employees with kasbon, what is left to repay (every kasbon's amount minus its
-- repayments) and what the next payslip deducts before the take-home floor (each open kasbon's
-- instalment, or what is left of it when that is less). An employee without kasbon has no row.
SELECT k.employee_id,
       sum(k.amount - coalesce(r.repaid, 0))::bigint AS outstanding,
       sum(least(k.installment, k.amount - coalesce(r.repaid, 0)))::bigint AS next_deduction
FROM kasbon k
LEFT JOIN (
    SELECT kr.kasbon_id, sum(kr.amount) AS repaid FROM kasbon_repayment kr
    WHERE kr.organization_id = @organization_id GROUP BY kr.kasbon_id
) r ON r.kasbon_id = k.id
WHERE k.organization_id = @organization_id AND k.employee_id = ANY(@employee_ids::uuid[])
GROUP BY k.employee_id;

-- name: InsertKasbon :one
-- Records nothing when the request id was used already (the caller then looks it up).
INSERT INTO kasbon (id, organization_id, employee_id, amount, installment, given_on, method, note,
                    request_id, recorded_by_staff_user_id)
VALUES (@id, @organization_id, @employee_id, @amount, @installment, @given_on, @method, @note,
        @request_id, @recorded_by_staff_user_id)
ON CONFLICT (organization_id, request_id) DO NOTHING
RETURNING id;

-- name: GetKasbonByRequestID :one
SELECT id, employee_id, amount, installment, given_on, method, note, recorded_by_staff_user_id
FROM kasbon
WHERE organization_id = @organization_id AND request_id = @request_id;

-- name: ListEmployeeKasbon :many
-- An employee's kasbon, the latest given first, each with what was repaid and the name of the
-- member who recorded it.
SELECT k.id, k.amount, k.installment, k.given_on, k.method, k.note, k.created_at,
       su.name AS recorded_by_name,
       coalesce((SELECT sum(r.amount) FROM kasbon_repayment r
                 WHERE r.organization_id = k.organization_id AND r.kasbon_id = k.id), 0)::bigint AS repaid
FROM kasbon k
LEFT JOIN staff_user su ON su.id = k.recorded_by_staff_user_id
WHERE k.organization_id = @organization_id AND k.employee_id = @employee_id
ORDER BY k.given_on DESC, k.seq DESC;

-- name: GetEmployeeKasbon :one
-- One kasbon of the employee (ListEmployeeKasbon's columns); no row when it is another's.
SELECT k.id, k.amount, k.installment, k.given_on, k.method, k.note, k.created_at,
       su.name AS recorded_by_name,
       coalesce((SELECT sum(r.amount) FROM kasbon_repayment r
                 WHERE r.organization_id = k.organization_id AND r.kasbon_id = k.id), 0)::bigint AS repaid
FROM kasbon k
LEFT JOIN staff_user su ON su.id = k.recorded_by_staff_user_id
WHERE k.organization_id = @organization_id AND k.employee_id = @employee_id AND k.id = @id;

-- name: ListEmployeeKasbonRepayments :many
-- Every repayment of an employee's kasbon, the earliest first, with the recorder's name.
SELECT r.id, r.kasbon_id, r.amount, r.kind, r.payslip_id, r.received_on, r.note, r.created_at,
       su.name AS recorded_by_name
FROM kasbon_repayment r
JOIN kasbon k ON k.organization_id = r.organization_id AND k.id = r.kasbon_id
LEFT JOIN staff_user su ON su.id = r.recorded_by_staff_user_id
WHERE r.organization_id = @organization_id AND k.employee_id = @employee_id
ORDER BY r.received_on, r.seq;

-- name: InsertKasbonCashRepayment :one
-- A cash repayment. Records nothing when the request id was used already. The
-- kasbon_repayment_within_amount trigger refuses one above what is left.
INSERT INTO kasbon_repayment (id, organization_id, kasbon_id, amount, kind, received_on, note,
                              request_id, recorded_by_staff_user_id)
VALUES (@id, @organization_id, @kasbon_id, @amount, 'cash', @received_on, @note,
        @request_id, @recorded_by_staff_user_id)
ON CONFLICT (organization_id, request_id) DO NOTHING
RETURNING id;

-- name: GetKasbonRepaymentByRequestID :one
SELECT r.id, r.kasbon_id, k.employee_id, r.amount, r.received_on, r.note, r.recorded_by_staff_user_id
FROM kasbon_repayment r
JOIN kasbon k ON k.organization_id = r.organization_id AND k.id = r.kasbon_id
WHERE r.organization_id = @organization_id AND r.request_id = @request_id;

-- name: InsertPayrollAdjustment :one
-- Records nothing when the request id was used already (the caller then looks it up).
INSERT INTO payroll_adjustment (id, organization_id, employee_id, month, kind, amount, note,
                                request_id, created_by_staff_user_id)
VALUES (@id, @organization_id, @employee_id, @month, @kind, @amount, @note,
        @request_id, @created_by_staff_user_id)
ON CONFLICT (organization_id, request_id) DO NOTHING
RETURNING id;

-- name: GetPayrollAdjustmentByRequestID :one
SELECT id, employee_id, month, kind, amount, note, created_by_staff_user_id
FROM payroll_adjustment
WHERE organization_id = @organization_id AND request_id = @request_id;

-- name: ListEmployeeAdjustments :many
-- An employee's adjustments for a month, the earliest recorded first, each with its void when
-- there is one and the members' names.
SELECT a.id, a.month, a.kind, a.amount, a.note, a.created_at, cu.name AS created_by_name,
       v.reason AS void_reason, v.created_at AS voided_at, vu.name AS voided_by_name
FROM payroll_adjustment a
LEFT JOIN staff_user cu ON cu.id = a.created_by_staff_user_id
LEFT JOIN payroll_adjustment_void v ON v.organization_id = a.organization_id AND v.adjustment_id = a.id
LEFT JOIN staff_user vu ON vu.id = v.voided_by_staff_user_id
WHERE a.organization_id = @organization_id AND a.employee_id = @employee_id AND a.month = @month
ORDER BY a.seq;

-- name: GetEmployeeAdjustment :one
-- One adjustment of the employee (ListEmployeeAdjustments' columns); no row when it is another's.
SELECT a.id, a.month, a.kind, a.amount, a.note, a.created_at, cu.name AS created_by_name,
       v.reason AS void_reason, v.created_at AS voided_at, vu.name AS voided_by_name
FROM payroll_adjustment a
LEFT JOIN staff_user cu ON cu.id = a.created_by_staff_user_id
LEFT JOIN payroll_adjustment_void v ON v.organization_id = a.organization_id AND v.adjustment_id = a.id
LEFT JOIN staff_user vu ON vu.id = v.voided_by_staff_user_id
WHERE a.organization_id = @organization_id AND a.employee_id = @employee_id AND a.id = @id;

-- name: InsertPayrollAdjustmentVoid :execrows
-- Voids an adjustment once; 0 rows when it was voided already.
INSERT INTO payroll_adjustment_void (adjustment_id, organization_id, reason, voided_by_staff_user_id)
VALUES (@adjustment_id, @organization_id, @reason, @voided_by_staff_user_id)
ON CONFLICT (adjustment_id) DO NOTHING;
