-- Runs in an organization scope (store.WithOrgTx). employee_pay and lease_collector_change are
-- append-only: there is no UPDATE or DELETE on them here, and a trigger rejects them. employee
-- rows are updated (master data) but never deleted.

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
