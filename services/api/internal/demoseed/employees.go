package demoseed

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/farrelfauzan/cashflow-app/services/api/internal/listing"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/payroll"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/phone"
)

// employeeSpec is a person the organization pays (slice 7): a member of the app or someone with
// no account. Its pay rises, kasbon and adjustments are written only by the run that creates it,
// so a second run changes nothing.
type employeeSpec struct {
	Name, JobTitle, Phone string
	// Property is where they work; empty means every property.
	Property string
	// Member is the phone of the linked member; empty means no account.
	Member     string
	Commission bool
	Started    time.Time
	BasePay    int64 // from Started
	Raises     []raiseSpec
	Kasbon     []kasbonSpec
	// Adjustments are entered for the current month (Asia/Jakarta).
	Adjustments []adjustmentSpec
}

// raiseSpec is a later base pay, from a day after the start.
type raiseSpec struct {
	From   time.Time
	Amount int64
}

// kasbonSpec is a kasbon given DaysAgo days before today (never before the start), with Repaid
// paid back in cash the same day when it is above 0.
type kasbonSpec struct {
	Amount, Installment, Repaid int64
	DaysAgo                     int
	Method, Note                string
}

type adjustmentSpec struct {
	Kind   string
	Amount int64
	Note   string
}

// ensureEmployees creates the employees the organization does not have yet, matched by name.
func (s *seeder) ensureEmployees(ctx context.Context) error {
	if len(s.spec.Employees) == 0 {
		return nil
	}
	existing, err := listing.All(func(pg listing.Page) (listing.Result[payroll.Employee], error) {
		return s.d.Payroll.List(ctx, s.p, payroll.ListQuery{Page: pg})
	})
	if err != nil {
		return fmt.Errorf("listing employees: %w", err)
	}
	have := map[string]bool{}
	for _, e := range existing {
		have[e.Name] = true
	}
	for _, es := range s.spec.Employees {
		if have[es.Name] {
			continue
		}
		if err := s.createEmployee(ctx, es); err != nil {
			return fmt.Errorf("employee %s: %w", es.Name, err)
		}
	}
	return nil
}

func (s *seeder) createEmployee(ctx context.Context, es employeeSpec) error {
	d := payroll.Details{Name: es.Name, JobTitle: es.JobTitle, Phone: es.Phone, CommissionEligible: es.Commission}
	if es.Property != "" {
		id, ok := s.props[es.Property]
		if !ok {
			return fmt.Errorf("unknown property %q", es.Property)
		}
		d.PropertyID = &id
	}
	if es.Member != "" {
		number, err := phone.Normalize(es.Member)
		if err != nil {
			return err
		}
		id, ok := s.staff[number]
		if !ok {
			return fmt.Errorf("unknown member %s", es.Member)
		}
		d.MembershipID = &id
	}
	e, err := s.d.Payroll.Create(ctx, s.p, payroll.NewEmployee{Details: d, StartedOn: es.Started, BasePay: es.BasePay})
	if err != nil {
		return err
	}
	for _, r := range es.Raises {
		if _, err := s.d.Payroll.SetPay(ctx, s.p, e.ID, payroll.PayInput{BasePay: r.Amount, EffectiveFrom: r.From}); err != nil {
			return fmt.Errorf("raising pay: %w", err)
		}
	}
	for _, ks := range es.Kasbon {
		given := s.today.AddDate(0, 0, -ks.DaysAgo)
		if given.Before(es.Started) {
			given = es.Started
		}
		k, _, err := s.d.Payroll.CreateKasbon(ctx, s.p, e.ID, payroll.KasbonInput{
			Amount: ks.Amount, Installment: ks.Installment, GivenOn: given, Method: ks.Method, Note: ks.Note,
			RequestID: uuid.New(),
		})
		if err != nil {
			return fmt.Errorf("giving kasbon: %w", err)
		}
		if ks.Repaid > 0 {
			if _, _, err := s.d.Payroll.RecordKasbonRepayment(ctx, s.p, e.ID, k.ID, payroll.RepaymentInput{
				Amount: ks.Repaid, ReceivedOn: given, Note: "Dicicil tunai", RequestID: uuid.New(),
			}); err != nil {
				return fmt.Errorf("repaying kasbon: %w", err)
			}
		}
	}
	for _, as := range es.Adjustments {
		if _, _, err := s.d.Payroll.CreateAdjustment(ctx, s.p, e.ID, payroll.AdjustmentInput{
			Month: s.today, Kind: as.Kind, Amount: as.Amount, Note: as.Note, RequestID: uuid.New(),
		}); err != nil {
			return fmt.Errorf("adding %s: %w", as.Kind, err)
		}
	}
	return nil
}
