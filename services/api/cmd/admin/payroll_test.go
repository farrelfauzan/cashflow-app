package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

// noConnect is an env whose database must never be opened.
func noConnect(t *testing.T, out io.Writer) env {
	t.Helper()
	return env{
		lookup: func(string) (string, bool) { return "", false },
		connect: func(context.Context, io.Writer) (conn, error) {
			t.Fatal("must not connect")
			return conn{}, nil
		},
		stdout: out,
		stderr: io.Discard,
	}
}

func TestPayrollCommandsRefuseBadFlagsBeforeConnecting(t *testing.T) {
	t.Parallel()
	const org = "6f1c2a3e-0000-4000-8000-000000000001"
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"settings without flags", []string{"set-payroll-settings"}, "needs -org"},
		{"settings with only -org", []string{"set-payroll-settings", "-org", org}, "at least one setting"},
		{"settings with a bad -org", []string{"set-payroll-settings", "-org", "griya", "-pay-day", "0"}, "-org must be an organization id"},
		{"compute on day 0", []string{"set-payroll-settings", "-org", org, "-compute-day", "0"}, "-compute-day must be 1 to 28"},
		{"compute on the 29th", []string{"set-payroll-settings", "-org", org, "-compute-day", "29"}, "-compute-day must be 1 to 28"},
		{"approve on the 29th", []string{"set-payroll-settings", "-org", org, "-approve-by-day", "29"}, "-approve-by-day must be 0 to 28"},
		{"pay on day -1", []string{"set-payroll-settings", "-org", org, "-pay-day", "-1"}, "-pay-day must be 0 to 28"},
		{"an unknown mode", []string{"set-payroll-settings", "-org", org, "-commission-mode", "bulanan"}, "-commission-mode must be full or installment"},
		{"a negative commission", []string{"set-payroll-settings", "-org", org, "-commission-amount", "-1"}, "-commission-amount must be 0"},
		{"too many grace days", []string{"set-payroll-settings", "-org", org, "-commission-grace-days", "32"}, "-commission-grace-days must be 0 to 31"},
		{"a day that is not a number", []string{"set-payroll-settings", "-org", org, "-pay-day", "akhir"}, "invalid value"},
		{"a stray argument to settings", []string{"set-payroll-settings", "-org", org, "-pay-day", "0", "x"}, "takes no arguments"},
		{"threshold without flags", []string{"set-expense-threshold"}, "needs -org and -amount"},
		{"threshold with a bad -org", []string{"set-expense-threshold", "-org", "griya", "-amount", "1"}, "-org must be an organization id"},
		{"threshold without -amount", []string{"set-expense-threshold", "-org", org}, "-amount must be 0"},
		{"a negative threshold", []string{"set-expense-threshold", "-org", org, "-amount", "-5"}, "-amount must be 0"},
		{"a stray argument to threshold", []string{"set-expense-threshold", "-org", org, "-amount", "1", "x"}, "takes no arguments"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			err := run(context.Background(), tc.args, noConnect(t, &out))
			require.ErrorContains(t, err, tc.wantErr)
			require.Empty(t, out.String())
		})
	}
}

func TestPayrollCommandsConnectWithAValidRequest(t *testing.T) {
	t.Parallel()
	const org = "6f1c2a3e-0000-4000-8000-000000000001"
	for name, args := range map[string][]string{
		"settings":  {"set-payroll-settings", "-org", org, "-compute-day", "20", "-pay-day", "0"},
		"threshold": {"set-expense-threshold", "-org", org, "-amount", "0"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			connectErr := errors.New("no database in unit tests")
			connected := false
			err := run(context.Background(), args, env{
				lookup: func(string) (string, bool) { return "", false },
				connect: func(context.Context, io.Writer) (conn, error) {
					connected = true
					return conn{}, connectErr
				},
				stderr: io.Discard,
			})
			require.ErrorIs(t, err, connectErr)
			require.True(t, connected)
		})
	}
}
