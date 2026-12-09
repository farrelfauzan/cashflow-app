//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/farrelfauzan/cashflow-app/services/api/internal/org"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/testenv"
)

// TestPayrollCommands runs set-payroll-settings and set-expense-threshold as an operator would:
// flags left out keep their value, the stored settings are printed, and a change that puts the
// days out of order is refused.
func TestPayrollCommands(t *testing.T) {
	ctx := context.Background()
	te := testenv.New(t)
	o := te.CreateOrg(t, "Griya Sejahtera", "0812731")

	raw := make([]byte, 32)
	_, err := rand.Read(raw)
	require.NoError(t, err)
	t.Setenv("APP_ENV", "production")
	t.Setenv("DATABASE_URL", te.URLs.App)
	t.Setenv("SECRETS_KEY", "ops-1:"+base64.StdEncoding.EncodeToString(raw))
	t.Setenv("SECRETS_KEY_PREVIOUS", "")
	admin := func(args ...string) (string, error) {
		var out, errOut bytes.Buffer
		err := run(ctx, args, env{lookup: os.LookupEnv, connect: connect, stdout: &out, stderr: &errOut})
		return out.String(), err
	}
	id := o.ID.String()

	out, err := admin("set-payroll-settings", "-org", id, "-compute-day", "20", "-commission-mode", "installment", "-commission-grace-days", "3")
	require.NoError(t, err)
	require.Equal(t, "organization "+id+"\ncompute day 20\napprove-by day 27\npay day last\n"+
		"commission mode installment\ncommission amount 10000\ncommission grace days 3\n", out)
	got, err := te.Orgs.PayrollSettings(ctx, o.ID)
	require.NoError(t, err)
	require.Equal(t, org.PayrollSettings{
		ComputeDay: 20, ApproveByDay: 27, PayDay: 0, CommissionMode: org.CommissionInstallment,
		CommissionAmount: 10_000, CommissionGraceDays: 3,
	}, got)

	_, err = admin("set-payroll-settings", "-org", id, "-pay-day", "26")
	require.ErrorIs(t, err, org.ErrInvalidSettings, "paying before the approve-by day")

	out, err = admin("set-expense-threshold", "-org", id, "-amount", "1500000")
	require.NoError(t, err)
	require.Equal(t, "organization "+id+"\nexpense threshold 1500000\n", out)
	threshold, err := te.Orgs.ExpenseThreshold(ctx, o.ID)
	require.NoError(t, err)
	require.Equal(t, int64(1_500_000), threshold)
}
