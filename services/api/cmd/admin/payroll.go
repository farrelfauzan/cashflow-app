package main

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"github.com/google/uuid"

	"github.com/farrelfauzan/cashflow-app/services/api/internal/authz"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/org"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/platform/clock"
)

// setPayrollSettings changes the payroll settings named by its flags, keeps the others, and
// prints them all. Each flag's range is checked before it connects to the database; the order of
// the days is checked against the stored values by the org service.
func setPayrollSettings(ctx context.Context, args []string, e env) error {
	fs := flag.NewFlagSet("set-payroll-settings", flag.ContinueOnError)
	fs.SetOutput(e.stderr)
	orgFlag := fs.String("org", "", "the organization id")
	computeDay := fs.Int("compute-day", 0, "the day payslips are computed, 1 to 28")
	approveByDay := fs.Int("approve-by-day", 0, "the day the Supervisor approves by, 1 to 28 or 0 for the last day")
	payDay := fs.Int("pay-day", 0, "the day pay goes out, 1 to 28 or 0 for the last day")
	mode := fs.String("commission-mode", "", "full or installment")
	amount := fs.Int64("commission-amount", 0, "rupiah per invoice paid on time")
	grace := fs.Int("commission-grace-days", 0, "days after the due date that still count as on time, 0 to 31")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("set-payroll-settings takes no arguments besides its flags\n%s", usage)
	}
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if *orgFlag == "" {
		return fmt.Errorf("set-payroll-settings needs -org\n%s", usage)
	}
	orgID, err := uuid.Parse(*orgFlag)
	if err != nil || orgID == uuid.Nil {
		return errors.New("set-payroll-settings: -org must be an organization id (a UUID)")
	}
	if len(given) == 1 {
		return fmt.Errorf("set-payroll-settings needs at least one setting to change\n%s", usage)
	}
	switch {
	case given["compute-day"] && (*computeDay < 1 || *computeDay > 28):
		return errors.New("set-payroll-settings: -compute-day must be 1 to 28")
	case given["approve-by-day"] && (*approveByDay < 0 || *approveByDay > 28):
		return errors.New("set-payroll-settings: -approve-by-day must be 0 to 28 (0 is the last day)")
	case given["pay-day"] && (*payDay < 0 || *payDay > 28):
		return errors.New("set-payroll-settings: -pay-day must be 0 to 28 (0 is the last day)")
	case given["commission-mode"] && *mode != org.CommissionFull && *mode != org.CommissionInstallment:
		return errors.New("set-payroll-settings: -commission-mode must be full or installment")
	case given["commission-amount"] && (*amount < 0 || *amount > org.MaxSettingAmount):
		return fmt.Errorf("set-payroll-settings: -commission-amount must be 0 to %d", org.MaxSettingAmount)
	case given["commission-grace-days"] && (*grace < 0 || *grace > org.MaxCommissionGraceDays):
		return fmt.Errorf("set-payroll-settings: -commission-grace-days must be 0 to %d", org.MaxCommissionGraceDays)
	}

	cn, err := e.connect(ctx, e.stderr)
	if err != nil {
		return err
	}
	defer cn.store.Close()

	svc := org.NewService(cn.store, authz.NewService(cn.store, clock.System(), cn.log))
	ps, err := svc.PayrollSettings(ctx, orgID)
	if err != nil {
		return fmt.Errorf("reading the payroll settings of organization %s: %w", orgID, err)
	}
	if given["compute-day"] {
		ps.ComputeDay = *computeDay
	}
	if given["approve-by-day"] {
		ps.ApproveByDay = *approveByDay
	}
	if given["pay-day"] {
		ps.PayDay = *payDay
	}
	if given["commission-mode"] {
		ps.CommissionMode = *mode
	}
	if given["commission-amount"] {
		ps.CommissionAmount = *amount
	}
	if given["commission-grace-days"] {
		ps.CommissionGraceDays = *grace
	}
	if err := svc.SetPayrollSettings(ctx, orgID, ps); err != nil {
		return fmt.Errorf("setting the payroll settings of organization %s: %w", orgID, err)
	}
	_, err = fmt.Fprintf(e.stdout,
		"organization %s\ncompute day %d\napprove-by day %s\npay day %s\ncommission mode %s\ncommission amount %d\ncommission grace days %d\n",
		orgID, ps.ComputeDay, dayText(ps.ApproveByDay), dayText(ps.PayDay), ps.CommissionMode, ps.CommissionAmount, ps.CommissionGraceDays)
	return err
}

// dayText prints a payroll day, with 0 as the last day of the month.
func dayText(d int) string {
	if d == org.LastDayOfMonth {
		return "last"
	}
	return fmt.Sprint(d)
}

// setExpenseThreshold sets an organization's expense approval threshold and prints it. The flags
// are checked before it connects to the database.
func setExpenseThreshold(ctx context.Context, args []string, e env) error {
	fs := flag.NewFlagSet("set-expense-threshold", flag.ContinueOnError)
	fs.SetOutput(e.stderr)
	orgFlag := fs.String("org", "", "the organization id")
	amount := fs.Int64("amount", -1, "rupiah above which an expense waits for the Supervisor's approval")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("set-expense-threshold takes no arguments besides its flags\n%s", usage)
	}
	if *orgFlag == "" {
		return fmt.Errorf("set-expense-threshold needs -org and -amount\n%s", usage)
	}
	orgID, err := uuid.Parse(*orgFlag)
	if err != nil || orgID == uuid.Nil {
		return errors.New("set-expense-threshold: -org must be an organization id (a UUID)")
	}
	if *amount < 0 || *amount > org.MaxSettingAmount {
		return fmt.Errorf("set-expense-threshold: -amount must be 0 to %d", org.MaxSettingAmount)
	}

	cn, err := e.connect(ctx, e.stderr)
	if err != nil {
		return err
	}
	defer cn.store.Close()

	svc := org.NewService(cn.store, authz.NewService(cn.store, clock.System(), cn.log))
	if err := svc.SetExpenseThreshold(ctx, orgID, *amount); err != nil {
		return fmt.Errorf("setting the expense threshold of organization %s: %w", orgID, err)
	}
	_, err = fmt.Fprintf(e.stdout, "organization %s\nexpense threshold %d\n", orgID, *amount)
	return err
}
