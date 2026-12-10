package payroll

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/farrelfauzan/cashflow-app/services/api/internal/authz"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/platform/store/dbgen"
)

// Kasbon methods: how the money was handed over.
const (
	MethodCash     = "cash"
	MethodTransfer = "transfer"
)

// Kasbon statuses: open while something is left to repay.
const (
	KasbonOpen = "open"
	KasbonPaid = "paid"
)

// Repayment kinds: early in cash, or deducted from a paid payslip (written by payroll payments).
const (
	RepaymentCash    = "cash"
	RepaymentPayslip = "payslip"
)

// maxNoteLength is the longest note on a kasbon, a repayment or an adjustment, and the longest
// void reason.
const maxNoteLength = 500

var (
	// ErrKasbonNotFound means the employee has no such kasbon.
	ErrKasbonNotFound = errors.New("payroll: kasbon not found")
	// ErrRepaymentAboveOutstanding means a repayment is more than what is left of the kasbon.
	ErrRepaymentAboveOutstanding = errors.New("payroll: repayment above what is left of the kasbon")
	// ErrRequestIDReused means a requestId already recorded something else.
	ErrRequestIDReused = errors.New("payroll: request id used for something else")
)

// errRepeat rolls back the transaction of a repeated request, its audit row included; the caller
// answers what the first request recorded.
var errRepeat = errors.New("payroll: repeated request")

// Kasbon is an advance on pay and what was repaid of it.
type Kasbon struct {
	ID          uuid.UUID
	Amount      int64
	Installment int64     // rupiah deducted per payday
	GivenOn     time.Time // calendar day
	Method      string    // MethodCash or MethodTransfer
	Note        *string
	Repaid      int64
	Outstanding int64 // Amount − Repaid
	// NextDeduction is what the next payslip deducts before the take-home floor: the instalment,
	// or Outstanding when less (0 once paid).
	NextDeduction int64
	Status        string // KasbonOpen or KasbonPaid
	RecordedAt    time.Time
	// RecordedByName is the member who recorded it.
	RecordedByName *string
	// Repayments are the earliest first.
	Repayments []Repayment
}

// Repayment is money paid back on a kasbon.
type Repayment struct {
	ID     uuid.UUID
	Amount int64
	Kind   string // RepaymentCash or RepaymentPayslip
	// PayslipID is the payslip that deducted it, for RepaymentPayslip.
	PayslipID      *uuid.UUID
	ReceivedOn     time.Time // calendar day
	Note           *string
	RecordedAt     time.Time
	RecordedByName *string
}

// KasbonInput is a new kasbon.
type KasbonInput struct {
	Amount      int64
	Installment int64
	GivenOn     time.Time
	Method      string
	Note        string
	RequestID   uuid.UUID
}

// RepaymentInput is a cash repayment of a kasbon.
type RepaymentInput struct {
	Amount     int64
	ReceivedOn time.Time
	Note       string
	RequestID  uuid.UUID
}

// ListKasbon returns an employee's kasbon, the latest given first, each with its repayments. It
// needs employee:read. Errors: ErrNotFound.
func (s *Service) ListKasbon(ctx context.Context, p authz.Principal, employeeID uuid.UUID) ([]Kasbon, error) {
	var out []Kasbon
	err := s.store.WithOrgTx(ctx, p.OrganizationID, func(tx pgx.Tx) error {
		if err := s.authz.Authorize(ctx, tx, p, request(authz.ActionEmployeeRead, employeeID)); err != nil {
			return err
		}
		q := dbgen.New(tx)
		if _, err := getRow(ctx, q, p.OrganizationID, employeeID); err != nil {
			return err
		}
		var err error
		out, err = listKasbon(ctx, q, p.OrganizationID, employeeID)
		return err
	})
	return out, err
}

// CreateKasbon records a kasbon given to an employee on a day between their start and, once set,
// their last day, and not after today. It needs employee:manage, which is audited.
//
// The same requestId with the same input from the same member records nothing and answers the
// kasbon with created false (its transaction, audit row included, rolled back); anything else
// under it is ErrRequestIDReused. Errors: ErrNotFound, *InputError.
func (s *Service) CreateKasbon(ctx context.Context, p authz.Principal, employeeID uuid.UUID, in KasbonInput) (Kasbon, bool, error) {
	in, err := s.validKasbon(in)
	if err != nil {
		return Kasbon{}, false, err
	}
	org := p.OrganizationID
	var out Kasbon
	err = s.store.WithOrgTx(ctx, org, func(tx pgx.Tx) error {
		if err := s.authz.Authorize(ctx, tx, p, request(authz.ActionEmployeeManage, employeeID)); err != nil {
			return err
		}
		q := dbgen.New(tx)
		emp, err := lock(ctx, q, org, employeeID)
		if err != nil {
			return err
		}
		// After the lock: a request with the same id that committed meanwhile is seen here.
		if prev, err := q.GetKasbonByRequestID(ctx, dbgen.GetKasbonByRequestIDParams{OrganizationID: org, RequestID: in.RequestID}); err == nil {
			same := prev.EmployeeID == employeeID && prev.RecordedByStaffUserID == p.UserID && prev.Amount == in.Amount &&
				prev.Installment == in.Installment && prev.GivenOn.Equal(in.GivenOn) && prev.Method == in.Method &&
				deref(prev.Note) == in.Note
			if !same {
				return ErrRequestIDReused
			}
			if out, err = getKasbon(ctx, q, org, employeeID, prev.ID); err != nil {
				return err
			}
			return errRepeat
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("loading the kasbon of a repeated request: %w", err)
		}
		if err := withinEmployment(emp, in.GivenOn, "givenOn", "Tanggal kasbon"); err != nil {
			return err
		}
		id, err := q.InsertKasbon(ctx, dbgen.InsertKasbonParams{
			ID: uuid.New(), OrganizationID: org, EmployeeID: employeeID, Amount: in.Amount, Installment: in.Installment,
			GivenOn: in.GivenOn, Method: in.Method, Note: optional(in.Note), RequestID: in.RequestID,
			RecordedByStaffUserID: p.UserID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			// The request id belongs to another employee's kasbon, recorded after the check above.
			return ErrRequestIDReused
		}
		if err != nil {
			return fmt.Errorf("saving the kasbon: %w", err)
		}
		out, err = getKasbon(ctx, q, org, employeeID, id)
		return err
	})
	if errors.Is(err, errRepeat) {
		return out, false, nil
	}
	if err != nil {
		return Kasbon{}, false, err
	}
	return out, true, nil
}

// RecordKasbonRepayment records money an employee paid back in cash before payday, on a day
// between the kasbon's day and today, at most what is left (else ErrRepaymentAboveOutstanding).
// It answers the kasbon with its repayments. It needs employee:manage, which is audited.
//
// A repeated requestId answers like CreateKasbon's. Errors: ErrNotFound, ErrKasbonNotFound,
// *InputError, ErrRepaymentAboveOutstanding, ErrRequestIDReused.
func (s *Service) RecordKasbonRepayment(ctx context.Context, p authz.Principal, employeeID, kasbonID uuid.UUID, in RepaymentInput) (Kasbon, bool, error) {
	in, err := s.validRepayment(in)
	if err != nil {
		return Kasbon{}, false, err
	}
	org := p.OrganizationID
	var out Kasbon
	err = s.store.WithOrgTx(ctx, org, func(tx pgx.Tx) error {
		if err := s.authz.Authorize(ctx, tx, p, request(authz.ActionEmployeeManage, employeeID)); err != nil {
			return err
		}
		q := dbgen.New(tx)
		if _, err := lock(ctx, q, org, employeeID); err != nil {
			return err
		}
		if prev, err := q.GetKasbonRepaymentByRequestID(ctx, dbgen.GetKasbonRepaymentByRequestIDParams{OrganizationID: org, RequestID: uuid.NullUUID{UUID: in.RequestID, Valid: true}}); err == nil {
			same := prev.EmployeeID == employeeID && prev.KasbonID == kasbonID && prev.RecordedByStaffUserID == p.UserID &&
				prev.Amount == in.Amount && prev.ReceivedOn.Equal(in.ReceivedOn) && deref(prev.Note) == in.Note
			if !same {
				return ErrRequestIDReused
			}
			if out, err = getKasbon(ctx, q, org, employeeID, kasbonID); err != nil {
				return err
			}
			return errRepeat
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("loading the repayment of a repeated request: %w", err)
		}
		k, err := getKasbon(ctx, q, org, employeeID, kasbonID)
		if err != nil {
			return err
		}
		if in.ReceivedOn.Before(k.GivenOn) {
			return &InputError{Field: "receivedOn", Message: "Tanggal pelunasan tidak boleh sebelum tanggal kasbon."}
		}
		if in.Amount > k.Outstanding {
			return ErrRepaymentAboveOutstanding
		}
		_, err = q.InsertKasbonCashRepayment(ctx, dbgen.InsertKasbonCashRepaymentParams{
			ID: uuid.New(), OrganizationID: org, KasbonID: kasbonID, Amount: in.Amount, ReceivedOn: in.ReceivedOn,
			Note: optional(in.Note), RequestID: uuid.NullUUID{UUID: in.RequestID, Valid: true}, RecordedByStaffUserID: p.UserID,
		})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrRequestIDReused // used for another employee's repayment meanwhile
		case isCheckViolation(err, "kasbon_repayment_within_amount"):
			return ErrRepaymentAboveOutstanding
		case err != nil:
			return fmt.Errorf("saving the repayment: %w", err)
		}
		out, err = getKasbon(ctx, q, org, employeeID, kasbonID)
		return err
	})
	if errors.Is(err, errRepeat) {
		return out, false, nil
	}
	if err != nil {
		return Kasbon{}, false, err
	}
	return out, true, nil
}

func (s *Service) validKasbon(in KasbonInput) (KasbonInput, error) {
	in.Note = strings.TrimSpace(in.Note)
	in.GivenOn = calendarDay(in.GivenOn)
	switch {
	case in.RequestID == uuid.Nil:
		return in, &InputError{Field: "requestId", Message: "requestId wajib diisi."}
	case in.Amount <= 0 || in.Amount > MaxBasePay:
		return in, &InputError{Field: "amount", Message: "Jumlah kasbon harus Rp1 sampai Rp1.000.000.000.000."}
	case in.Installment <= 0:
		return in, &InputError{Field: "installment", Message: "Cicilan per gajian harus lebih dari Rp0."}
	case in.Installment > in.Amount:
		return in, &InputError{Field: "installment", Message: "Cicilan per gajian tidak boleh lebih dari jumlah kasbon."}
	case in.Method != MethodCash && in.Method != MethodTransfer:
		return in, &InputError{Field: "method", Message: "Cara pemberian harus tunai atau transfer."}
	case in.GivenOn.IsZero():
		return in, &InputError{Field: "givenOn", Message: "Tanggal kasbon wajib diisi."}
	case in.GivenOn.After(s.today()):
		return in, &InputError{Field: "givenOn", Message: "Tanggal kasbon tidak boleh setelah hari ini."}
	case len([]rune(in.Note)) > maxNoteLength:
		return in, &InputError{Field: "note", Message: fmt.Sprintf("Catatan paling panjang %d huruf.", maxNoteLength)}
	}
	return in, nil
}

func (s *Service) validRepayment(in RepaymentInput) (RepaymentInput, error) {
	in.Note = strings.TrimSpace(in.Note)
	in.ReceivedOn = calendarDay(in.ReceivedOn)
	switch {
	case in.RequestID == uuid.Nil:
		return in, &InputError{Field: "requestId", Message: "requestId wajib diisi."}
	case in.Amount <= 0 || in.Amount > MaxBasePay:
		return in, &InputError{Field: "amount", Message: "Jumlah pelunasan harus Rp1 sampai Rp1.000.000.000.000."}
	case in.ReceivedOn.IsZero():
		return in, &InputError{Field: "receivedOn", Message: "Tanggal pelunasan wajib diisi."}
	case in.ReceivedOn.After(s.today()):
		return in, &InputError{Field: "receivedOn", Message: "Tanggal pelunasan tidak boleh setelah hari ini."}
	case len([]rune(in.Note)) > maxNoteLength:
		return in, &InputError{Field: "note", Message: fmt.Sprintf("Catatan paling panjang %d huruf.", maxNoteLength)}
	}
	return in, nil
}

// withinEmployment checks that day is on or after the employee started and, once they have a
// last day, on or before it. what names the date in the message.
func withinEmployment(emp dbgen.LockEmployeeRow, day time.Time, field, what string) error {
	if day.Before(emp.StartedOn) {
		return &InputError{Field: field, Message: what + " tidak boleh sebelum tanggal mulai kerja."}
	}
	if emp.EndedOn != nil && day.After(*emp.EndedOn) {
		return &InputError{Field: field, Message: what + " tidak boleh setelah tanggal berhenti kerja."}
	}
	return nil
}

func listKasbon(ctx context.Context, q *dbgen.Queries, org, employeeID uuid.UUID) ([]Kasbon, error) {
	rows, err := q.ListEmployeeKasbon(ctx, dbgen.ListEmployeeKasbonParams{OrganizationID: org, EmployeeID: employeeID})
	if err != nil {
		return nil, fmt.Errorf("listing kasbon: %w", err)
	}
	repayments, err := listRepayments(ctx, q, org, employeeID)
	if err != nil {
		return nil, err
	}
	out := make([]Kasbon, len(rows))
	for i, r := range rows {
		out[i] = toKasbon(dbgen.GetEmployeeKasbonRow(r), repayments[r.ID])
	}
	return out, nil
}

func getKasbon(ctx context.Context, q *dbgen.Queries, org, employeeID, id uuid.UUID) (Kasbon, error) {
	r, err := q.GetEmployeeKasbon(ctx, dbgen.GetEmployeeKasbonParams{OrganizationID: org, EmployeeID: employeeID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Kasbon{}, ErrKasbonNotFound
	}
	if err != nil {
		return Kasbon{}, fmt.Errorf("loading kasbon: %w", err)
	}
	repayments, err := listRepayments(ctx, q, org, employeeID)
	if err != nil {
		return Kasbon{}, err
	}
	return toKasbon(r, repayments[id]), nil
}

// listRepayments returns the repayments of an employee's kasbon by kasbon id, the earliest first.
func listRepayments(ctx context.Context, q *dbgen.Queries, org, employeeID uuid.UUID) (map[uuid.UUID][]Repayment, error) {
	rows, err := q.ListEmployeeKasbonRepayments(ctx, dbgen.ListEmployeeKasbonRepaymentsParams{OrganizationID: org, EmployeeID: employeeID})
	if err != nil {
		return nil, fmt.Errorf("listing kasbon repayments: %w", err)
	}
	out := make(map[uuid.UUID][]Repayment)
	for _, r := range rows {
		out[r.KasbonID] = append(out[r.KasbonID], Repayment{
			ID: r.ID, Amount: r.Amount, Kind: r.Kind, PayslipID: ptrUUID(r.PayslipID), ReceivedOn: r.ReceivedOn,
			Note: r.Note, RecordedAt: r.CreatedAt, RecordedByName: r.RecordedByName,
		})
	}
	return out, nil
}

func toKasbon(r dbgen.GetEmployeeKasbonRow, repayments []Repayment) Kasbon {
	k := Kasbon{
		ID: r.ID, Amount: r.Amount, Installment: r.Installment, GivenOn: r.GivenOn, Method: r.Method, Note: r.Note,
		Repaid: r.Repaid, Outstanding: r.Amount - r.Repaid, Status: KasbonOpen,
		RecordedAt: r.CreatedAt, RecordedByName: r.RecordedByName, Repayments: repayments,
	}
	if k.Repayments == nil {
		k.Repayments = []Repayment{}
	}
	k.NextDeduction = min(k.Installment, k.Outstanding)
	if k.Outstanding == 0 {
		k.Status = KasbonPaid
	}
	return k
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func isCheckViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23514" && pgErr.ConstraintName == constraint
}
