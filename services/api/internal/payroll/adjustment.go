package payroll

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/farrelfauzan/cashflow-app/services/api/internal/authz"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/platform/store/dbgen"
)

// Adjustment kinds: overtime and bonus add to a payslip, a deduction ("potongan lain") takes off.
const (
	AdjustmentOvertime  = "overtime"
	AdjustmentBonus     = "bonus"
	AdjustmentDeduction = "deduction"
)

var (
	// ErrAdjustmentNotFound means the employee has no such adjustment.
	ErrAdjustmentNotFound = errors.New("payroll: adjustment not found")
	// ErrAdjustmentVoided means the adjustment was voided already.
	ErrAdjustmentVoided = errors.New("payroll: adjustment already voided")
)

// Adjustment is overtime, a bonus or a deduction of an employee for a month.
type Adjustment struct {
	ID         uuid.UUID
	Month      time.Time // the first day of the month
	Kind       string    // AdjustmentOvertime, AdjustmentBonus or AdjustmentDeduction
	Amount     int64     // always positive; Kind says which way it goes
	Note       string
	RecordedAt time.Time
	// RecordedByName is the member who recorded it.
	RecordedByName *string
	// Void is set once the adjustment is voided; it then no longer counts.
	Void *AdjustmentVoid
	// AllowedActions are what the caller may do with it now: ActionVoid, or none.
	AllowedActions []string
}

// ActionVoid is the action on an adjustment that voidPayrollAdjustment takes.
const ActionVoid = "void"

// AdjustmentVoid says who voided an adjustment, when and why.
type AdjustmentVoid struct {
	Reason       string
	VoidedAt     time.Time
	VoidedByName *string
}

// AdjustmentInput is a new adjustment.
type AdjustmentInput struct {
	Month     time.Time // any day of the month
	Kind      string
	Amount    int64
	Note      string
	RequestID uuid.UUID
}

// ListAdjustments returns an employee's adjustments for a month, voided ones included, the earliest
// recorded first. It needs employee:read. Errors: ErrNotFound.
func (s *Service) ListAdjustments(ctx context.Context, p authz.Principal, employeeID uuid.UUID, month time.Time) ([]Adjustment, error) {
	month = firstOfMonth(month)
	if month.IsZero() {
		return nil, &InputError{Field: "month", Message: "Bulan wajib diisi."}
	}
	var out []Adjustment
	err := s.store.WithOrgTx(ctx, p.OrganizationID, func(tx pgx.Tx) error {
		if err := s.authz.Authorize(ctx, tx, p, request(authz.ActionEmployeeRead, employeeID)); err != nil {
			return err
		}
		q := dbgen.New(tx)
		if _, err := getRow(ctx, q, p.OrganizationID, employeeID); err != nil {
			return err
		}
		rows, err := q.ListEmployeeAdjustments(ctx, dbgen.ListEmployeeAdjustmentsParams{
			OrganizationID: p.OrganizationID, EmployeeID: employeeID, Month: month,
		})
		if err != nil {
			return fmt.Errorf("listing adjustments: %w", err)
		}
		out = make([]Adjustment, len(rows))
		for i, r := range rows {
			out[i] = withActions(p, employeeID, toAdjustment(dbgen.GetEmployeeAdjustmentRow(r)))
		}
		return nil
	})
	return out, err
}

// CreateAdjustment records overtime, a bonus or a deduction of an employee for a month: a month
// they worked in (from the month they started to the month of their last day), at the latest next
// month. It needs employee:manage, which is audited.
//
// A repeated requestId answers like CreateKasbon's. Errors: ErrNotFound, *InputError,
// ErrRequestIDReused.
func (s *Service) CreateAdjustment(ctx context.Context, p authz.Principal, employeeID uuid.UUID, in AdjustmentInput) (Adjustment, bool, error) {
	in, err := validAdjustment(in)
	if err != nil {
		return Adjustment{}, false, err
	}
	org := p.OrganizationID
	var out Adjustment
	err = s.store.WithOrgTx(ctx, org, func(tx pgx.Tx) error {
		if err := s.authz.Authorize(ctx, tx, p, request(authz.ActionEmployeeManage, employeeID)); err != nil {
			return err
		}
		q := dbgen.New(tx)
		emp, err := lock(ctx, q, org, employeeID)
		if err != nil {
			return err
		}
		if prev, err := q.GetPayrollAdjustmentByRequestID(ctx, dbgen.GetPayrollAdjustmentByRequestIDParams{OrganizationID: org, RequestID: in.RequestID}); err == nil {
			same := prev.EmployeeID == employeeID && prev.CreatedByStaffUserID == p.UserID && prev.Month.Equal(in.Month) &&
				prev.Kind == in.Kind && prev.Amount == in.Amount && prev.Note == in.Note
			if !same {
				return ErrRequestIDReused
			}
			if out, err = getAdjustment(ctx, q, org, employeeID, prev.ID); err != nil {
				return err
			}
			return errRepeat
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("loading the adjustment of a repeated request: %w", err)
		}
		if err := s.workedMonth(emp, in.Month); err != nil {
			return err
		}
		id, err := q.InsertPayrollAdjustment(ctx, dbgen.InsertPayrollAdjustmentParams{
			ID: uuid.New(), OrganizationID: org, EmployeeID: employeeID, Month: in.Month, Kind: in.Kind,
			Amount: in.Amount, Note: in.Note, RequestID: in.RequestID, CreatedByStaffUserID: p.UserID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRequestIDReused // used for another employee's adjustment meanwhile
		}
		if err != nil {
			return fmt.Errorf("saving the adjustment: %w", err)
		}
		out, err = getAdjustment(ctx, q, org, employeeID, id)
		return err
	})
	if errors.Is(err, errRepeat) {
		return withActions(p, employeeID, out), false, nil
	}
	if err != nil {
		return Adjustment{}, false, err
	}
	return withActions(p, employeeID, out), true, nil
}

// VoidAdjustment voids a wrong adjustment with a reason, once (else ErrAdjustmentVoided). The row
// stays; a payslip computed after the void leaves it out. It needs employee:manage, which is
// audited. Errors: ErrNotFound, ErrAdjustmentNotFound, *InputError, ErrAdjustmentVoided.
func (s *Service) VoidAdjustment(ctx context.Context, p authz.Principal, employeeID, adjustmentID uuid.UUID, reason string) (Adjustment, error) {
	reason = strings.TrimSpace(reason)
	switch {
	case reason == "":
		return Adjustment{}, &InputError{Field: "reason", Message: "Alasan pembatalan wajib diisi."}
	case len([]rune(reason)) > maxNoteLength:
		return Adjustment{}, &InputError{Field: "reason", Message: fmt.Sprintf("Alasan paling panjang %d huruf.", maxNoteLength)}
	}
	org := p.OrganizationID
	var out Adjustment
	err := s.store.WithOrgTx(ctx, org, func(tx pgx.Tx) error {
		if err := s.authz.Authorize(ctx, tx, p, request(authz.ActionEmployeeManage, employeeID)); err != nil {
			return err
		}
		q := dbgen.New(tx)
		if _, err := lock(ctx, q, org, employeeID); err != nil {
			return err
		}
		cur, err := getAdjustment(ctx, q, org, employeeID, adjustmentID)
		if err != nil {
			return err
		}
		if cur.Void != nil {
			return ErrAdjustmentVoided
		}
		n, err := q.InsertPayrollAdjustmentVoid(ctx, dbgen.InsertPayrollAdjustmentVoidParams{
			AdjustmentID: adjustmentID, OrganizationID: org, Reason: reason, VoidedByStaffUserID: p.UserID,
		})
		if err != nil {
			return fmt.Errorf("voiding the adjustment: %w", err)
		}
		if n == 0 {
			return ErrAdjustmentVoided
		}
		out, err = getAdjustment(ctx, q, org, employeeID, adjustmentID)
		return err
	})
	return withActions(p, employeeID, out), err
}

// withActions sets what p may do with the adjustment now: void it while it is not voided and p
// may manage the employee. It evaluates the policy without auditing; the void itself is checked
// and audited. P7-4 also leaves out a month whose run is approved.
func withActions(p authz.Principal, employeeID uuid.UUID, a Adjustment) Adjustment {
	a.AllowedActions = []string{}
	if a.ID != uuid.Nil && a.Void == nil && authz.Allowed(p, request(authz.ActionEmployeeManage, employeeID)) {
		a.AllowedActions = append(a.AllowedActions, ActionVoid)
	}
	return a
}

func validAdjustment(in AdjustmentInput) (AdjustmentInput, error) {
	in.Note = strings.TrimSpace(in.Note)
	in.Month = firstOfMonth(in.Month)
	switch {
	case in.RequestID == uuid.Nil:
		return in, &InputError{Field: "requestId", Message: "requestId wajib diisi."}
	case in.Month.IsZero():
		return in, &InputError{Field: "month", Message: "Bulan wajib diisi."}
	case in.Kind != AdjustmentOvertime && in.Kind != AdjustmentBonus && in.Kind != AdjustmentDeduction:
		return in, &InputError{Field: "kind", Message: "Jenis harus lembur, bonus atau potongan."}
	case in.Amount <= 0 || in.Amount > MaxBasePay:
		return in, &InputError{Field: "amount", Message: "Jumlah harus Rp1 sampai Rp1.000.000.000.000."}
	case in.Note == "":
		return in, &InputError{Field: "note", Message: "Keterangan wajib diisi."}
	case len([]rune(in.Note)) > maxNoteLength:
		return in, &InputError{Field: "note", Message: fmt.Sprintf("Keterangan paling panjang %d huruf.", maxNoteLength)}
	}
	return in, nil
}

// workedMonth checks that month (its first day) is one the employee worked in, and not after next
// month in Asia/Jakarta.
func (s *Service) workedMonth(emp dbgen.LockEmployeeRow, month time.Time) error {
	if month.Before(firstOfMonth(emp.StartedOn)) {
		return &InputError{Field: "month", Message: "Bulan tidak boleh sebelum bulan mulai kerja."}
	}
	if emp.EndedOn != nil && month.After(firstOfMonth(*emp.EndedOn)) {
		return &InputError{Field: "month", Message: "Bulan tidak boleh setelah bulan berhenti kerja."}
	}
	if month.After(firstOfMonth(s.today()).AddDate(0, 1, 0)) {
		return &InputError{Field: "month", Message: "Bulan paling jauh bulan depan."}
	}
	return nil
}

func getAdjustment(ctx context.Context, q *dbgen.Queries, org, employeeID, id uuid.UUID) (Adjustment, error) {
	r, err := q.GetEmployeeAdjustment(ctx, dbgen.GetEmployeeAdjustmentParams{OrganizationID: org, EmployeeID: employeeID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Adjustment{}, ErrAdjustmentNotFound
	}
	if err != nil {
		return Adjustment{}, fmt.Errorf("loading adjustment: %w", err)
	}
	return toAdjustment(r), nil
}

func toAdjustment(r dbgen.GetEmployeeAdjustmentRow) Adjustment {
	a := Adjustment{
		ID: r.ID, Month: r.Month, Kind: r.Kind, Amount: r.Amount, Note: r.Note,
		RecordedAt: r.CreatedAt, RecordedByName: r.CreatedByName,
	}
	if r.VoidedAt != nil {
		a.Void = &AdjustmentVoid{Reason: deref(r.VoidReason), VoidedAt: *r.VoidedAt, VoidedByName: r.VoidedByName}
	}
	return a
}

// firstOfMonth is the first day of t's month as midnight UTC, like a date column; the zero time
// stays zero.
func firstOfMonth(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}
