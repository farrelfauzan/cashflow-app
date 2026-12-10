package authz

import (
	"slices"
	"strings"
)

// Actions the code checks today. Every action is "resource:verb".
const (
	ActionMemberRead   = "member:read"
	ActionMemberInvite = "member:invite"
	ActionMemberManage = "member:manage"
	ActionRoleAssign   = "role:assign"

	ActionPropertyRead   = "property:read"
	ActionPropertyManage = "property:manage"
	ActionUnitRead       = "unit:read"
	ActionUnitManage     = "unit:manage"

	ActionTenantRead   = "tenant:read"
	ActionTenantManage = "tenant:manage"
	ActionLeaseManage  = "lease:manage"

	// ActionChargeRead and ActionChargeRecord are a lease's metered amounts (listrik, air): read
	// them and record one month's amount. Both are checked on the lease.
	ActionChargeRead   = "charge:read"
	ActionChargeRecord = "charge:record"

	// ActionInvoiceCreate is recorded, as a system action with no actor, for each invoice the
	// generate task makes. No member is checked for it: generation is the platform's own work.
	ActionInvoiceCreate = "invoice:create"
	ActionInvoiceRead   = "invoice:read"
	// ActionInvoiceShare mints a tenant payment link for an invoice, or revokes all of its links
	// ("Salin link bayar"). It is checked on the invoice, in its lease's property and assigned to
	// its collector, and audited.
	ActionInvoiceShare  = "invoice:share"
	ActionPaymentRead   = "payment:read"
	ActionPaymentRecord = "payment:record"
	// ActionPaymentCheck is the admin checking money others recorded: a manual payment, a deposit's
	// count.
	ActionPaymentCheck = "payment:check"
	// ActionPaymentProof is sending a photo of a tenant's bank transfer for the admin to check
	// (decision 49): a member who got it from the tenant, checked on the tenant through each of
	// its active leases. It records no money. The tenant sends their own through a payment link,
	// which grants it without a principal.
	ActionPaymentProof     = "payment:proof"
	ActionCorrectionCreate = "correction:create"

	// ActionPromiseRead and ActionPromiseCreate are a tenant's payment promises: list them, and
	// make one or edit the active one (an edit is a new version). Both are checked on the tenant,
	// through each of its leases. A tenant makes their own through a payment link, which grants it
	// without a principal.
	ActionPromiseRead   = "promise:read"
	ActionPromiseCreate = "promise:create"

	// ActionCashRecord is cash a member collects from a tenant in the field, checked on the tenant
	// through each of its leases (the karyawan's self is the lease's collector). ActionCashDeposit
	// is the cash a member holds and hands over, checked on the member's own cash (self).
	ActionCashRecord  = "cash:record"
	ActionCashDeposit = "cash:deposit"
	// ActionCashRead is reading every member's cash and deposits (the Supervisor).
	ActionCashRead = "cash:read"

	// ActionVisitRead and ActionVisitRecord are the karyawan's visit list and the outcomes they
	// record on it, checked on the tenant through each of its active leases (decision 47).
	ActionVisitRead   = "visit:read"
	ActionVisitRecord = "visit:record"

	ActionReportRead = "report:read"

	// ActionEmployeeRead and ActionEmployeeManage are the organization's employees and their base
	// pay history (decision 59): list and read them, and add, change or give a new base pay. Both
	// are checked on the whole organization (employee is in orgWideResources).
	ActionEmployeeRead   = "employee:read"
	ActionEmployeeManage = "employee:manage"
)

// catalog lists every action the app knows, by resource. A policy may only name these, or
// wildcards that match at least one of them, so a typo in a policy fails validation instead
// of silently granting nothing.
var catalog = map[string][]string{
	"organization": {"read"},
	"settings":     {"read", "update"},
	"member":       {"read", "invite", "manage"},
	"role":         {"read", "assign", "manage"},
	"property":     {"read", "manage"},
	"unit":         {"read", "manage"},
	"tenant":       {"read", "manage"},
	"lease":        {"read", "manage"},
	"charge":       {"read", "record"},
	"invoice":      {"read", "create", "send-reminder", "share"},
	"payment":      {"read", "record", "check", "proof"},
	"correction":   {"read", "create"},
	"promise":      {"read", "create"},
	"visit":        {"read", "record"},
	"cash":         {"read", "record", "deposit"},
	"employee":     {"read", "manage"},
	"payroll":      {"read", "check", "approve", "record"},
	"payslip":      {"read"},
	"expense":      {"read", "create", "approve"},
	"ledger":       {"read"},
	"distribution": {"read", "manage"},
	"report":       {"read"},
	"audit":        {"read"},
}

// orgWideResources are the resources whose records never belong to a property, so a role
// limited to one property grants nothing on them (decision 15) and Capabilities reports deny
// rather than conditional. Add a resource here when its records never carry a property.
var orgWideResources = map[string]bool{
	"organization": true,
	"settings":     true,
	"member":       true,
	"role":         true,
	// Employees, payroll runs and payslips belong to the whole organization (decision 59).
	"employee": true,
	"payroll":  true,
	"payslip":  true,
}

var allActions = func() []string {
	var out []string
	for resource, verbs := range catalog {
		for _, verb := range verbs {
			out = append(out, resource+":"+verb)
		}
	}
	slices.Sort(out)
	return out
}()

// Actions returns every action in the catalog, sorted.
func Actions() []string { return slices.Clone(allActions) }

// IsAction reports whether a is an exact catalog action (no wildcards).
func IsAction(a string) bool {
	_, found := slices.BinarySearch(allActions, a)
	return found
}

// sensitive actions are written to the audit log even when they are allowed.
var sensitive = map[string]bool{
	"settings:update":     true,
	"member:invite":       true,
	"member:manage":       true,
	"role:assign":         true,
	"role:manage":         true,
	"property:manage":     true,
	"unit:manage":         true,
	"tenant:manage":       true,
	"lease:manage":        true,
	"charge:record":       true,
	"payment:record":      true,
	"payment:check":       true,
	"payment:proof":       true,
	"correction:create":   true,
	"promise:create":      true,
	"cash:record":         true,
	"cash:deposit":        true,
	"employee:manage":     true,
	"payroll:check":       true,
	"payroll:approve":     true,
	"payroll:record":      true,
	"expense:create":      true,
	"expense:approve":     true,
	"distribution:manage": true,
	"invoice:create":      true,
	"invoice:share":       true,
}

// IsSensitive reports whether an allowed action must still be audited.
func IsSensitive(action string) bool { return sensitive[action] }

// matchesAnyAction reports whether the pattern matches at least one catalog action.
func matchesAnyAction(pattern string) bool {
	for _, a := range allActions {
		if matchWildcard(pattern, a) {
			return true
		}
	}
	return false
}

// validActionPattern checks the shape "resource:verb", where either side may use *. A lone
// "*" is allowed and means every action.
func validActionPattern(p string) bool {
	if p == "*" {
		return true
	}
	resource, verb, ok := strings.Cut(p, ":")
	return ok && validPatternPart(resource) && validPatternPart(verb)
}

func validPatternPart(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && r != '-' && r != '*' {
			return false
		}
	}
	return true
}
