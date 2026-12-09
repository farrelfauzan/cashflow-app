package org

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/farrelfauzan/cashflow-app/services/api/internal/authz"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/platform/store/dbgen"
)

// The broken-promise threshold's bounds and default (decision 41.4): how many broken promises
// put a tenant on the karyawan visit list.
const (
	MinBrokenPromiseThreshold     = 1
	MaxBrokenPromiseThreshold     = 10
	DefaultBrokenPromiseThreshold = 2
)

var (
	// ErrThresholdOutOfRange means a broken-promise threshold outside 1 to 10.
	ErrThresholdOutOfRange = fmt.Errorf("org: the broken-promise threshold must be %d to %d",
		MinBrokenPromiseThreshold, MaxBrokenPromiseThreshold)
	// ErrOrganizationNotFound means no organization has that id.
	ErrOrganizationNotFound = errors.New("org: organization not found")
)

// settingsAuditAction is how changing an organization setting appears in the audit log.
const settingsAuditAction = "settings:update"

// SetBrokenPromiseThreshold sets how many broken promises put one of the organization's tenants on
// the karyawan visit list. It applies from the next promise that closes broken; open visit tasks
// stay as they are. It is the platform operator's action (cmd/admin) until the settings screen
// (W28), recorded in the organization's audit log with no acting member.
func (s *Service) SetBrokenPromiseThreshold(ctx context.Context, org uuid.UUID, n int) error {
	if n < MinBrokenPromiseThreshold || n > MaxBrokenPromiseThreshold {
		return ErrThresholdOutOfRange
	}
	if org == uuid.Nil {
		return ErrOrganizationNotFound
	}
	return s.store.WithOrgTx(ctx, org, func(tx pgx.Tx) error {
		rows, err := dbgen.New(tx).SetBrokenPromiseThreshold(ctx, dbgen.SetBrokenPromiseThresholdParams{
			ID: org, Threshold: int16(n), //nolint:gosec // checked above to be 1 to 10
		})
		if err != nil {
			return fmt.Errorf("org: setting the broken-promise threshold: %w", err)
		}
		if rows == 0 {
			return ErrOrganizationNotFound
		}
		return s.authz.RecordSystemAction(ctx, tx, org, settingsAuditAction,
			authz.Resource{Type: "organization", ID: org.String()})
	})
}

// BrokenPromiseThreshold returns the organization's broken-promise threshold.
func (s *Service) BrokenPromiseThreshold(ctx context.Context, org uuid.UUID) (int, error) {
	var n int16
	err := s.store.WithOrgTx(ctx, org, func(tx pgx.Tx) error {
		var err error
		n, err = dbgen.New(tx).GetBrokenPromiseThreshold(ctx, org)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrOrganizationNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("org: reading the broken-promise threshold: %w", err)
	}
	return int(n), nil
}

// Name returns the organization's name.
func (s *Service) Name(ctx context.Context, org uuid.UUID) (string, error) {
	var name string
	err := s.store.WithOrgTx(ctx, org, func(tx pgx.Tx) error {
		o, err := dbgen.New(tx).GetOrganization(ctx, org)
		name = o.Name
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrOrganizationNotFound
	}
	if err != nil {
		return "", fmt.Errorf("org: reading the name: %w", err)
	}
	return name, nil
}

// Commission modes (decision 58): commission counts when an invoice is paid in full, or per
// instalment in proportion to the rent share paid.
const (
	CommissionFull        = "full"
	CommissionInstallment = "installment"
)

// The bounds and defaults of the payroll settings (decisions 57, 58 and 60). A day of the month
// is 1 to 28, or LastDayOfMonth (0) for the month's last day.
const (
	LastDayOfMonth = 0
	// MaxSettingAmount is the largest rupiah amount a setting takes, as billing.MaxAmount.
	MaxSettingAmount           int64 = 1_000_000_000_000
	MaxCommissionGraceDays           = 31
	maxPayrollDay                    = 28
	DefaultPayrollComputeDay         = 25
	DefaultPayrollApproveByDay       = 27
	DefaultPayrollPayDay             = LastDayOfMonth
	DefaultCommissionAmount    int64 = 10_000
	DefaultExpenseThreshold    int64 = 1_000_000
)

// ErrInvalidSettings means a payroll or expense setting is out of range or out of order. The
// returned error wraps it with what is wrong.
var ErrInvalidSettings = errors.New("org: invalid settings")

// PayrollSettings are an organization's payroll dates and commission rule.
type PayrollSettings struct {
	// ComputeDay is when the month's payslips are computed, 1 to 28.
	ComputeDay int
	// ApproveByDay is the day the Supervisor approves by at the latest, and PayDay the day the
	// pay goes out: 1 to 28, or LastDayOfMonth. Compute < approve-by <= pay.
	ApproveByDay int
	PayDay       int
	// CommissionMode is CommissionFull or CommissionInstallment.
	CommissionMode string
	// CommissionAmount is the rupiah earned per invoice paid on time.
	CommissionAmount int64
	// CommissionGraceDays is how many days after the due date still count as on time, 0 to 31.
	CommissionGraceDays int
}

// Validate checks the settings' ranges and the order of the three days. Errors wrap
// ErrInvalidSettings.
func (ps PayrollSettings) Validate() error {
	dayOrEnd := func(d int) int {
		if d == LastDayOfMonth {
			return 31
		}
		return d
	}
	switch {
	case ps.ComputeDay < 1 || ps.ComputeDay > maxPayrollDay:
		return fmt.Errorf("%w: the compute day must be 1 to %d", ErrInvalidSettings, maxPayrollDay)
	case ps.ApproveByDay < 0 || ps.ApproveByDay > maxPayrollDay:
		return fmt.Errorf("%w: the approve-by day must be 1 to %d, or 0 for the last day", ErrInvalidSettings, maxPayrollDay)
	case ps.PayDay < 0 || ps.PayDay > maxPayrollDay:
		return fmt.Errorf("%w: the pay day must be 1 to %d, or 0 for the last day", ErrInvalidSettings, maxPayrollDay)
	case ps.ComputeDay >= dayOrEnd(ps.ApproveByDay):
		return fmt.Errorf("%w: the approve-by day must come after the compute day", ErrInvalidSettings)
	case dayOrEnd(ps.ApproveByDay) > dayOrEnd(ps.PayDay):
		return fmt.Errorf("%w: the pay day must not come before the approve-by day", ErrInvalidSettings)
	case ps.CommissionMode != CommissionFull && ps.CommissionMode != CommissionInstallment:
		return fmt.Errorf("%w: the commission mode must be %s or %s", ErrInvalidSettings, CommissionFull, CommissionInstallment)
	case ps.CommissionAmount < 0 || ps.CommissionAmount > MaxSettingAmount:
		return fmt.Errorf("%w: the commission amount must be 0 to %d", ErrInvalidSettings, MaxSettingAmount)
	case ps.CommissionGraceDays < 0 || ps.CommissionGraceDays > MaxCommissionGraceDays:
		return fmt.Errorf("%w: the commission grace days must be 0 to %d", ErrInvalidSettings, MaxCommissionGraceDays)
	}
	return nil
}

// SetPayrollSettings stores the organization's payroll dates and commission rule. They apply from
// the next computation. It is the platform operator's action (cmd/admin) until the settings
// screen (W28), recorded in the organization's audit log with no acting member.
func (s *Service) SetPayrollSettings(ctx context.Context, org uuid.UUID, ps PayrollSettings) error {
	if err := ps.Validate(); err != nil {
		return err
	}
	if org == uuid.Nil {
		return ErrOrganizationNotFound
	}
	return s.store.WithOrgTx(ctx, org, func(tx pgx.Tx) error {
		rows, err := dbgen.New(tx).SetPayrollSettings(ctx, dbgen.SetPayrollSettingsParams{
			ID: org,
			// Validate keeps the days within 0 to 28 and the grace days within 0 to 31.
			ComputeDay:          int16(ps.ComputeDay),          //nolint:gosec // checked above
			ApproveByDay:        int16(ps.ApproveByDay),        //nolint:gosec // checked above
			PayDay:              int16(ps.PayDay),              //nolint:gosec // checked above
			CommissionGraceDays: int16(ps.CommissionGraceDays), //nolint:gosec // checked above
			CommissionMode:      ps.CommissionMode,
			CommissionAmount:    ps.CommissionAmount,
		})
		if err != nil {
			return fmt.Errorf("org: setting the payroll settings: %w", err)
		}
		if rows == 0 {
			return ErrOrganizationNotFound
		}
		return s.authz.RecordSystemAction(ctx, tx, org, settingsAuditAction,
			authz.Resource{Type: "organization", ID: org.String()})
	})
}

// SetExpenseThreshold sets the amount above which an expense waits for the Supervisor's approval
// (decision 60), 0 to MaxSettingAmount rupiah. It is audited like SetPayrollSettings.
func (s *Service) SetExpenseThreshold(ctx context.Context, org uuid.UUID, amount int64) error {
	if amount < 0 || amount > MaxSettingAmount {
		return fmt.Errorf("%w: the expense threshold must be 0 to %d", ErrInvalidSettings, MaxSettingAmount)
	}
	if org == uuid.Nil {
		return ErrOrganizationNotFound
	}
	return s.store.WithOrgTx(ctx, org, func(tx pgx.Tx) error {
		rows, err := dbgen.New(tx).SetExpenseApprovalThreshold(ctx, dbgen.SetExpenseApprovalThresholdParams{ID: org, Threshold: amount})
		if err != nil {
			return fmt.Errorf("org: setting the expense threshold: %w", err)
		}
		if rows == 0 {
			return ErrOrganizationNotFound
		}
		return s.authz.RecordSystemAction(ctx, tx, org, settingsAuditAction,
			authz.Resource{Type: "organization", ID: org.String()})
	})
}

// PayrollSettings returns the organization's payroll settings.
func (s *Service) PayrollSettings(ctx context.Context, org uuid.UUID) (PayrollSettings, error) {
	r, err := s.settings(ctx, org)
	if err != nil {
		return PayrollSettings{}, err
	}
	return PayrollSettings{
		ComputeDay: int(r.PayrollComputeDay), ApproveByDay: int(r.PayrollApproveByDay), PayDay: int(r.PayrollPayDay),
		CommissionMode: r.CommissionMode, CommissionAmount: r.CommissionAmount,
		CommissionGraceDays: int(r.CommissionGraceDays),
	}, nil
}

// ExpenseThreshold returns the amount above which an expense waits for the Supervisor's approval.
func (s *Service) ExpenseThreshold(ctx context.Context, org uuid.UUID) (int64, error) {
	r, err := s.settings(ctx, org)
	return r.ExpenseApprovalThreshold, err
}

func (s *Service) settings(ctx context.Context, org uuid.UUID) (dbgen.GetPayrollSettingsRow, error) {
	var r dbgen.GetPayrollSettingsRow
	err := s.store.WithOrgTx(ctx, org, func(tx pgx.Tx) error {
		var err error
		r, err = dbgen.New(tx).GetPayrollSettings(ctx, org)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrOrganizationNotFound
	}
	if err != nil {
		return r, fmt.Errorf("org: reading the payroll settings: %w", err)
	}
	return r, nil
}
