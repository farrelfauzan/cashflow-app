// Package payroll keeps an organization's employees, their base pay history, their kasbon and the
// overtime, bonus and deductions entered for a month (slice 7, decision 59). Payslips, runs and
// commission come in later parts of the slice.
package payroll

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/farrelfauzan/cashflow-app/services/api/internal/authz"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/listing"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/phone"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/platform/clock"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/platform/store"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/platform/store/dbgen"
)

const (
	maxNameLength     = 100
	maxJobTitleLength = 50
	// MaxBasePay is the largest monthly base pay, in rupiah, as billing.MaxAmount.
	MaxBasePay int64 = 1_000_000_000_000
)

// Employee statuses: an employee has ended once their last day (EndedOn) is before today in
// Asia/Jakarta.
const (
	StatusActive = "active"
	StatusEnded  = "ended"
)

// listSorts are the orders List accepts.
var listSorts = map[string]bool{"name": true, "-name": true, "startedOn": true, "-startedOn": true}

var (
	// ErrNotFound means there is no such employee in the organization.
	ErrNotFound = errors.New("payroll: employee not found")
	// ErrMembershipTaken means another employee of the organization is linked to the membership.
	ErrMembershipTaken = errors.New("payroll: membership already linked to an employee")
	// ErrPayBeforeStart means a base pay would take effect before the employee started.
	ErrPayBeforeStart = errors.New("payroll: pay takes effect before the employee started")
	// ErrPayAfterEnd means a base pay would take effect after the employee's last day.
	ErrPayAfterEnd = errors.New("payroll: pay takes effect after the employee's last day")
)

// InputError names the field that is wrong. Message is safe to show to the user.
type InputError struct {
	Field   string
	Message string
}

func (e *InputError) Error() string { return fmt.Sprintf("payroll: %s: %s", e.Field, e.Message) }

// Employee is a person the organization pays, a member of the app or not.
type Employee struct {
	ID       uuid.UUID
	Name     string
	Phone    *string // E.164, nil when unknown
	JobTitle string
	// PropertyID is the property the employee works at; nil means every property.
	PropertyID   *uuid.UUID
	PropertyName *string
	// MembershipID links the employee to a member of the app; nil when they have no account.
	MembershipID       *uuid.UUID
	MemberName         *string
	CommissionEligible bool
	StartedOn          time.Time  // calendar day
	EndedOn            *time.Time // calendar day: the last day worked
	// Status is StatusActive, or StatusEnded once EndedOn is before today (Asia/Jakarta).
	Status string
	// CurrentBasePay is the monthly base pay in force today; nil before the first one applies.
	CurrentBasePay *int64
	// OutstandingKasbon is what is left to repay of every kasbon, in rupiah; 0 when none.
	OutstandingKasbon int64
	// NextKasbonDeduction is what the next payslip deducts for kasbon before the take-home floor:
	// each open kasbon's instalment, or what is left of it when less; 0 when none is open.
	NextKasbonDeduction int64
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// Details are what createEmployee and updateEmployee both set.
type Details struct {
	Name     string
	Phone    string // any common Indonesian mobile format; empty means none
	JobTitle string
	// PropertyID nil means every property.
	PropertyID         *uuid.UUID
	MembershipID       *uuid.UUID
	CommissionEligible bool
}

// NewEmployee is the input of Create: the employee and their first base pay, effective from
// StartedOn.
type NewEmployee struct {
	Details
	StartedOn time.Time
	BasePay   int64
}

// Update is the input of Update. It replaces every field but the start date, which never
// changes; a nil EndedOn clears it.
type Update struct {
	Details
	EndedOn *time.Time
}

// PayInput is a new base pay from a day on.
type PayInput struct {
	BasePay       int64
	EffectiveFrom time.Time
}

// Pay is one row of an employee's base pay history.
type Pay struct {
	ID             uuid.UUID
	BasePay        int64
	EffectiveFrom  time.Time // calendar day
	RecordedAt     time.Time
	RecordedByName *string
}

// ListQuery filters, orders and pages List. Zero values filter nothing.
type ListQuery struct {
	Page   listing.Page // the zero Page is listing.FirstPage
	Search listing.Search
	// PropertyID keeps the employees of that property (not those of every property).
	PropertyID uuid.UUID
	// Status is StatusActive or StatusEnded.
	Status string
	// Sort is name (the default) or startedOn; a leading - reverses it. The id breaks ties.
	Sort string
}

// Service manages employees and their pay.
type Service struct {
	store *store.Store
	authz *authz.Service
	clock clock.Clock
}

// NewService returns a Service. c decides "today" in Asia/Jakarta, for an employee's status and
// pay in force.
func NewService(st *store.Store, az *authz.Service, c clock.Clock) *Service {
	return &Service{store: st, authz: az, clock: c}
}

// List returns one page of the organization's employees. It needs employee:read for the whole
// organization.
func (s *Service) List(ctx context.Context, p authz.Principal, lq ListQuery) (listing.Result[Employee], error) {
	if lq.Page == (listing.Page{}) {
		lq.Page = listing.FirstPage
	}
	if lq.Sort == "" {
		lq.Sort = "name"
	}
	if !listSorts[lq.Sort] {
		return listing.Result[Employee]{}, &InputError{Field: "sort", Message: "Urutan tidak dikenal."}
	}
	if lq.Status != "" && lq.Status != StatusActive && lq.Status != StatusEnded {
		return listing.Result[Employee]{}, &InputError{Field: "status", Message: "Status tidak dikenal."}
	}
	out := listing.Result[Employee]{Page: lq.Page, Items: []Employee{}}
	today := s.today()
	err := s.store.WithOrgTx(ctx, p.OrganizationID, func(tx pgx.Tx) error {
		if err := s.authz.Authorize(ctx, tx, p, request(authz.ActionEmployeeRead, uuid.Nil)); err != nil {
			return err
		}
		q := dbgen.New(tx)
		args := dbgen.ListEmployeePageParams{
			OrganizationID: p.OrganizationID, Today: today,
			Q: lq.Search.Text, PhoneNational: lq.Search.PhoneNational, PhoneDigits: lq.Search.PhoneDigits,
			PropertyID: uuid.NullUUID{UUID: lq.PropertyID, Valid: lq.PropertyID != uuid.Nil},
			Sort:       lq.Sort, PageLimit: lq.Page.Limit(), PageOffset: lq.Page.Offset(),
		}
		if lq.Status != "" {
			args.Status = &lq.Status
		}
		var err error
		out.Total, err = q.CountEmployeePage(ctx, dbgen.CountEmployeePageParams{
			OrganizationID: args.OrganizationID, Today: args.Today, Q: args.Q, PhoneNational: args.PhoneNational,
			PhoneDigits: args.PhoneDigits, PropertyID: args.PropertyID, Status: args.Status,
		})
		if err != nil {
			return fmt.Errorf("counting employees: %w", err)
		}
		rows, err := q.ListEmployeePage(ctx, args)
		if err != nil {
			return fmt.Errorf("listing employees: %w", err)
		}
		ids := make([]uuid.UUID, len(rows))
		for i, r := range rows {
			ids[i] = r.ID
			out.Items = append(out.Items, toEmployee(dbgen.GetEmployeeRow(r), today))
		}
		pays, err := q.ListEmployeePayInForce(ctx, dbgen.ListEmployeePayInForceParams{
			OrganizationID: p.OrganizationID, EmployeeIds: ids, Day: today,
		})
		if err != nil {
			return fmt.Errorf("loading pay in force: %w", err)
		}
		inForce := make(map[uuid.UUID]int64, len(pays))
		for _, r := range pays {
			inForce[r.EmployeeID] = r.BasePay
		}
		for i := range out.Items {
			if pay, ok := inForce[out.Items[i].ID]; ok {
				out.Items[i].CurrentBasePay = &pay
			}
		}
		owed, err := outstandingKasbon(ctx, q, p.OrganizationID, ids)
		if err != nil {
			return err
		}
		for i := range out.Items {
			k := owed[out.Items[i].ID]
			out.Items[i].OutstandingKasbon, out.Items[i].NextKasbonDeduction = k.Outstanding, k.NextDeduction
		}
		return nil
	})
	return out, err
}

// Get returns one employee. It needs employee:read.
func (s *Service) Get(ctx context.Context, p authz.Principal, id uuid.UUID) (Employee, error) {
	var out Employee
	err := s.store.WithOrgTx(ctx, p.OrganizationID, func(tx pgx.Tx) error {
		if err := s.authz.Authorize(ctx, tx, p, request(authz.ActionEmployeeRead, id)); err != nil {
			return err
		}
		var err error
		out, err = s.load(ctx, dbgen.New(tx), p.OrganizationID, id)
		return err
	})
	return out, err
}

// Create adds an employee and their first base pay, effective from the day they start, in one
// transaction. It needs employee:manage, which is audited. Errors: *InputError, and
// ErrMembershipTaken when another employee is linked to the membership.
func (s *Service) Create(ctx context.Context, p authz.Principal, in NewEmployee) (Employee, error) {
	d, err := validDetails(in.Details)
	if err != nil {
		return Employee{}, err
	}
	in.StartedOn = calendarDay(in.StartedOn)
	switch {
	case in.StartedOn.IsZero():
		return Employee{}, &InputError{Field: "startedOn", Message: "Tanggal mulai kerja wajib diisi."}
	case in.BasePay < 0 || in.BasePay > MaxBasePay:
		return Employee{}, &InputError{Field: "basePay", Message: "Gaji pokok harus Rp0 sampai Rp1.000.000.000.000."}
	}
	id := uuid.New()
	var out Employee
	err = s.store.WithOrgTx(ctx, p.OrganizationID, func(tx pgx.Tx) error {
		if err := s.authz.Authorize(ctx, tx, p, request(authz.ActionEmployeeManage, id)); err != nil {
			return err
		}
		q := dbgen.New(tx)
		if err := checkLinks(ctx, q, p.OrganizationID, d, uuid.NullUUID{}); err != nil {
			return err
		}
		err := q.InsertEmployee(ctx, dbgen.InsertEmployeeParams{
			ID: id, OrganizationID: p.OrganizationID, Name: d.Name, Phone: d.phone(), JobTitle: d.JobTitle,
			PropertyID: nullUUID(d.PropertyID), MembershipID: nullUUID(d.MembershipID),
			CommissionEligible: d.CommissionEligible, StartedOn: in.StartedOn, CreatedByStaffUserID: p.UserID,
		})
		if err != nil {
			return employeeWriteError(err)
		}
		if _, err := q.InsertEmployeePay(ctx, dbgen.InsertEmployeePayParams{
			ID: uuid.New(), OrganizationID: p.OrganizationID, EmployeeID: id, BasePay: in.BasePay,
			EffectiveFrom: in.StartedOn, CreatedByStaffUserID: p.UserID,
		}); err != nil {
			return fmt.Errorf("saving the first base pay: %w", err)
		}
		out, err = s.load(ctx, q, p.OrganizationID, id)
		return err
	})
	return out, err
}

// Update replaces an employee's details and last day; the start date never changes. It needs
// employee:manage, which is audited. A membership that is newly linked must be active; one that
// stays linked may since have been disabled. Errors: ErrNotFound, *InputError, and
// ErrMembershipTaken.
func (s *Service) Update(ctx context.Context, p authz.Principal, id uuid.UUID, in Update) (Employee, error) {
	d, err := validDetails(in.Details)
	if err != nil {
		return Employee{}, err
	}
	if in.EndedOn != nil {
		day := calendarDay(*in.EndedOn)
		in.EndedOn = &day
	}
	var out Employee
	err = s.store.WithOrgTx(ctx, p.OrganizationID, func(tx pgx.Tx) error {
		if err := s.authz.Authorize(ctx, tx, p, request(authz.ActionEmployeeManage, id)); err != nil {
			return err
		}
		q := dbgen.New(tx)
		cur, err := lock(ctx, q, p.OrganizationID, id)
		if err != nil {
			return err
		}
		if in.EndedOn != nil && in.EndedOn.Before(cur.StartedOn) {
			return &InputError{Field: "endedOn", Message: "Tanggal berhenti kerja tidak boleh sebelum tanggal mulai kerja."}
		}
		if err := checkLinks(ctx, q, p.OrganizationID, d, cur.MembershipID); err != nil {
			return err
		}
		if _, err := q.UpdateEmployee(ctx, dbgen.UpdateEmployeeParams{
			OrganizationID: p.OrganizationID, ID: id, Name: d.Name, Phone: d.phone(), JobTitle: d.JobTitle,
			PropertyID: nullUUID(d.PropertyID), MembershipID: nullUUID(d.MembershipID),
			CommissionEligible: d.CommissionEligible, EndedOn: in.EndedOn,
		}); err != nil {
			return employeeWriteError(err)
		}
		out, err = s.load(ctx, q, p.OrganizationID, id)
		return err
	})
	return out, err
}

// SetPay records an employee's new base pay from a day on: on or after the day they started
// (else ErrPayBeforeStart) and, once they have a last day, on or before it (else ErrPayAfterEnd).
// Rows are never changed: a later pay is a new row, and on the same day the latest recorded one
// applies. It needs employee:manage, which is audited.
func (s *Service) SetPay(ctx context.Context, p authz.Principal, id uuid.UUID, in PayInput) (Pay, error) {
	in.EffectiveFrom = calendarDay(in.EffectiveFrom)
	switch {
	case in.BasePay < 0 || in.BasePay > MaxBasePay:
		return Pay{}, &InputError{Field: "basePay", Message: "Gaji pokok harus Rp0 sampai Rp1.000.000.000.000."}
	case in.EffectiveFrom.IsZero():
		return Pay{}, &InputError{Field: "effectiveFrom", Message: "Tanggal mulai berlaku wajib diisi."}
	}
	var out Pay
	err := s.store.WithOrgTx(ctx, p.OrganizationID, func(tx pgx.Tx) error {
		if err := s.authz.Authorize(ctx, tx, p, request(authz.ActionEmployeeManage, id)); err != nil {
			return err
		}
		q := dbgen.New(tx)
		cur, err := lock(ctx, q, p.OrganizationID, id)
		if err != nil {
			return err
		}
		if in.EffectiveFrom.Before(cur.StartedOn) {
			return ErrPayBeforeStart
		}
		if cur.EndedOn != nil && in.EffectiveFrom.After(*cur.EndedOn) {
			return ErrPayAfterEnd
		}
		row, err := q.InsertEmployeePay(ctx, dbgen.InsertEmployeePayParams{
			ID: uuid.New(), OrganizationID: p.OrganizationID, EmployeeID: id, BasePay: in.BasePay,
			EffectiveFrom: in.EffectiveFrom, CreatedByStaffUserID: p.UserID,
		})
		if err != nil {
			return fmt.Errorf("saving base pay: %w", err)
		}
		history, err := listPay(ctx, q, p.OrganizationID, id)
		if err != nil {
			return err
		}
		for _, h := range history {
			if h.ID == row.ID {
				out = h
				return nil
			}
		}
		return errors.New("payroll: the new pay is missing from the history")
	})
	return out, err
}

// ListPay returns an employee's whole base pay history, the latest effective date first and, on
// the same date, the latest recorded first. It needs employee:read.
func (s *Service) ListPay(ctx context.Context, p authz.Principal, id uuid.UUID) ([]Pay, error) {
	var out []Pay
	err := s.store.WithOrgTx(ctx, p.OrganizationID, func(tx pgx.Tx) error {
		if err := s.authz.Authorize(ctx, tx, p, request(authz.ActionEmployeeRead, id)); err != nil {
			return err
		}
		q := dbgen.New(tx)
		if _, err := getRow(ctx, q, p.OrganizationID, id); err != nil {
			return err
		}
		var err error
		out, err = listPay(ctx, q, p.OrganizationID, id)
		return err
	})
	return out, err
}

// PayInForce returns the employee's base pay in force on day (a calendar day), and false when none
// applies yet. It needs employee:read.
func (s *Service) PayInForce(ctx context.Context, p authz.Principal, id uuid.UUID, day time.Time) (int64, bool, error) {
	var (
		pay   int64
		found bool
	)
	err := s.store.WithOrgTx(ctx, p.OrganizationID, func(tx pgx.Tx) error {
		if err := s.authz.Authorize(ctx, tx, p, request(authz.ActionEmployeeRead, id)); err != nil {
			return err
		}
		q := dbgen.New(tx)
		if _, err := getRow(ctx, q, p.OrganizationID, id); err != nil {
			return err
		}
		var err error
		pay, found, err = payInForce(ctx, q, p.OrganizationID, id, calendarDay(day))
		return err
	})
	return pay, found, err
}

// request is an employee action on the whole organization (no property, decision 59); id may be
// uuid.Nil for the collection.
func request(action string, id uuid.UUID) authz.Request {
	res := authz.Resource{Type: "employee"}
	if id != uuid.Nil {
		res.ID = id.String()
	}
	return authz.Request{Action: action, Resource: res}
}

// validDetails checks the fields Create and Update share and returns them trimmed, with the
// phone in E.164. Errors are *InputError.
func validDetails(d Details) (Details, error) {
	d.Name = strings.TrimSpace(d.Name)
	d.JobTitle = strings.TrimSpace(d.JobTitle)
	d.Phone = strings.TrimSpace(d.Phone)
	switch {
	case d.Name == "":
		return d, &InputError{Field: "name", Message: "Nama karyawan wajib diisi."}
	case len([]rune(d.Name)) > maxNameLength:
		return d, &InputError{Field: "name", Message: fmt.Sprintf("Nama karyawan paling panjang %d huruf.", maxNameLength)}
	case len([]rune(d.JobTitle)) > maxJobTitleLength:
		return d, &InputError{Field: "jobTitle", Message: fmt.Sprintf("Jabatan paling panjang %d huruf.", maxJobTitleLength)}
	case d.CommissionEligible && d.MembershipID == nil:
		return d, &InputError{Field: "commissionEligible",
			Message: "Hanya karyawan yang punya akun di aplikasi yang bisa mendapat komisi tagih. Pilih anggotanya dulu."}
	}
	if d.Phone != "" {
		number, err := phone.Normalize(d.Phone)
		if err != nil || !mobileNumber.MatchString(number) {
			return d, &InputError{Field: "phone", Message: "Nomor WhatsApp harus nomor HP Indonesia yang valid."}
		}
		d.Phone = number
	}
	return d, nil
}

// mobileNumber is an Indonesian mobile number in E.164, the same rule as the employee_phone_e164
// CHECK, so a landline (021...) is a 400 here, never a database error.
var mobileNumber = regexp.MustCompile(`^\+628[0-9]{8,11}$`)

func (d Details) phone() *string {
	if d.Phone == "" {
		return nil
	}
	return &d.Phone
}

// checkLinks checks that the property and the membership belong to the organization, and that a
// membership other than the one already linked (current) is active. Errors are *InputError.
func checkLinks(ctx context.Context, q *dbgen.Queries, org uuid.UUID, d Details, current uuid.NullUUID) error {
	if d.PropertyID != nil {
		ok, err := q.EmployeePropertyExists(ctx, dbgen.EmployeePropertyExistsParams{OrganizationID: org, ID: *d.PropertyID})
		if err != nil {
			return fmt.Errorf("checking property: %w", err)
		}
		if !ok {
			return &InputError{Field: "propertyId", Message: "Properti tidak ditemukan."}
		}
	}
	if d.MembershipID == nil {
		return nil
	}
	status, err := q.EmployeeMembershipStatus(ctx, dbgen.EmployeeMembershipStatusParams{OrganizationID: org, ID: *d.MembershipID})
	if errors.Is(err, pgx.ErrNoRows) {
		return &InputError{Field: "membershipId", Message: "Anggota tidak ditemukan."}
	}
	if err != nil {
		return fmt.Errorf("checking membership: %w", err)
	}
	unchanged := current.Valid && current.UUID == *d.MembershipID
	if status != "active" && !unchanged {
		return &InputError{Field: "membershipId", Message: "Anggota ini sedang nonaktif."}
	}
	return nil
}

func employeeWriteError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "employee_membership_unique" {
		return ErrMembershipTaken
	}
	return fmt.Errorf("saving employee: %w", err)
}

func (s *Service) load(ctx context.Context, q *dbgen.Queries, org, id uuid.UUID) (Employee, error) {
	r, err := getRow(ctx, q, org, id)
	if err != nil {
		return Employee{}, err
	}
	today := s.today()
	e := toEmployee(r, today)
	pay, found, err := payInForce(ctx, q, org, id, today)
	if err != nil {
		return Employee{}, err
	}
	if found {
		e.CurrentBasePay = &pay
	}
	owed, err := outstandingKasbon(ctx, q, org, []uuid.UUID{id})
	if err != nil {
		return Employee{}, err
	}
	e.OutstandingKasbon, e.NextKasbonDeduction = owed[id].Outstanding, owed[id].NextDeduction
	return e, nil
}

// outstandingKasbon returns, by employee, what is left to repay of their kasbon and the next
// deduction; an employee without any is absent.
func outstandingKasbon(ctx context.Context, q *dbgen.Queries, org uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]dbgen.ListEmployeeOutstandingKasbonRow, error) {
	rows, err := q.ListEmployeeOutstandingKasbon(ctx, dbgen.ListEmployeeOutstandingKasbonParams{OrganizationID: org, EmployeeIds: ids})
	if err != nil {
		return nil, fmt.Errorf("loading outstanding kasbon: %w", err)
	}
	out := make(map[uuid.UUID]dbgen.ListEmployeeOutstandingKasbonRow, len(rows))
	for _, r := range rows {
		out[r.EmployeeID] = r
	}
	return out, nil
}

func getRow(ctx context.Context, q *dbgen.Queries, org, id uuid.UUID) (dbgen.GetEmployeeRow, error) {
	r, err := q.GetEmployee(ctx, dbgen.GetEmployeeParams{OrganizationID: org, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, fmt.Errorf("loading employee: %w", err)
	}
	return r, nil
}

func lock(ctx context.Context, q *dbgen.Queries, org, id uuid.UUID) (dbgen.LockEmployeeRow, error) {
	r, err := q.LockEmployee(ctx, dbgen.LockEmployeeParams{OrganizationID: org, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, fmt.Errorf("locking employee: %w", err)
	}
	return r, nil
}

func payInForce(ctx context.Context, q *dbgen.Queries, org, id uuid.UUID, day time.Time) (int64, bool, error) {
	pay, err := q.GetEmployeePayInForce(ctx, dbgen.GetEmployeePayInForceParams{OrganizationID: org, EmployeeID: id, Day: day})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("loading pay in force: %w", err)
	}
	return pay, true, nil
}

func listPay(ctx context.Context, q *dbgen.Queries, org, id uuid.UUID) ([]Pay, error) {
	rows, err := q.ListEmployeePay(ctx, dbgen.ListEmployeePayParams{OrganizationID: org, EmployeeID: id})
	if err != nil {
		return nil, fmt.Errorf("listing pay: %w", err)
	}
	out := make([]Pay, len(rows))
	for i, r := range rows {
		out[i] = Pay{ID: r.ID, BasePay: r.BasePay, EffectiveFrom: r.EffectiveFrom, RecordedAt: r.CreatedAt, RecordedByName: r.CreatedByName}
	}
	return out, nil
}

func toEmployee(r dbgen.GetEmployeeRow, today time.Time) Employee {
	e := Employee{
		ID: r.ID, Name: r.Name, Phone: r.Phone, JobTitle: r.JobTitle,
		PropertyID: ptrUUID(r.PropertyID), PropertyName: r.PropertyName,
		MembershipID: ptrUUID(r.MembershipID), MemberName: r.MemberName,
		CommissionEligible: r.CommissionEligible, StartedOn: r.StartedOn, EndedOn: r.EndedOn,
		Status: StatusActive, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.EndedOn != nil && r.EndedOn.Before(today) {
		e.Status = StatusEnded
	}
	return e
}

func (s *Service) today() time.Time { return calendarDay(s.clock.Now().In(clock.Jakarta)) }

// calendarDay is t's calendar day as midnight UTC, like a date column; the zero time stays zero.
func calendarDay(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func nullUUID(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
}

func ptrUUID(id uuid.NullUUID) *uuid.UUID {
	if !id.Valid {
		return nil
	}
	return &id.UUID
}
