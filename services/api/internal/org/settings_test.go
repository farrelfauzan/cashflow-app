package org_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/farrelfauzan/cashflow-app/services/api/internal/org"
)

func TestPayrollSettingsValidate(t *testing.T) {
	t.Parallel()
	defaults := org.PayrollSettings{
		ComputeDay: org.DefaultPayrollComputeDay, ApproveByDay: org.DefaultPayrollApproveByDay,
		PayDay: org.DefaultPayrollPayDay, CommissionMode: org.CommissionFull,
		CommissionAmount: org.DefaultCommissionAmount,
	}
	with := func(change func(*org.PayrollSettings)) org.PayrollSettings {
		ps := defaults
		change(&ps)
		return ps
	}
	tests := []struct {
		name  string
		ps    org.PayrollSettings
		valid bool
	}{
		{"the defaults", defaults, true},
		{"every day a real day", with(func(ps *org.PayrollSettings) { ps.ComputeDay, ps.ApproveByDay, ps.PayDay = 20, 25, 28 }), true},
		{"approve and pay on the same day", with(func(ps *org.PayrollSettings) { ps.ApproveByDay, ps.PayDay = 27, 27 }), true},
		{"approve and pay on the last day", with(func(ps *org.PayrollSettings) { ps.ApproveByDay, ps.PayDay = 0, 0 }), true},
		{"compute on the 28th, approve on the last day", with(func(ps *org.PayrollSettings) { ps.ComputeDay, ps.ApproveByDay = 28, 0 }), true},
		{"per instalment, with grace and no commission", with(func(ps *org.PayrollSettings) {
			ps.CommissionMode, ps.CommissionGraceDays, ps.CommissionAmount = org.CommissionInstallment, 31, 0
		}), true},
		{"compute on the last day", with(func(ps *org.PayrollSettings) { ps.ComputeDay = 0 }), false},
		{"compute on the 29th", with(func(ps *org.PayrollSettings) { ps.ComputeDay = 29 }), false},
		{"approve on the 29th", with(func(ps *org.PayrollSettings) { ps.ApproveByDay = 29 }), false},
		{"pay on a negative day", with(func(ps *org.PayrollSettings) { ps.PayDay = -1 }), false},
		{"approve on the compute day", with(func(ps *org.PayrollSettings) { ps.ApproveByDay = 25 }), false},
		{"approve before compute", with(func(ps *org.PayrollSettings) { ps.ApproveByDay = 20 }), false},
		{"pay before approve", with(func(ps *org.PayrollSettings) { ps.PayDay = 26 }), false},
		{"pay on a day before approving on the last day", with(func(ps *org.PayrollSettings) { ps.ApproveByDay, ps.PayDay = 0, 28 }), false},
		{"an unknown mode", with(func(ps *org.PayrollSettings) { ps.CommissionMode = "monthly" }), false},
		{"a negative commission", with(func(ps *org.PayrollSettings) { ps.CommissionAmount = -1 }), false},
		{"a commission above the limit", with(func(ps *org.PayrollSettings) { ps.CommissionAmount = org.MaxSettingAmount + 1 }), false},
		{"negative grace days", with(func(ps *org.PayrollSettings) { ps.CommissionGraceDays = -1 }), false},
		{"grace days above 31", with(func(ps *org.PayrollSettings) { ps.CommissionGraceDays = 32 }), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.ps.Validate()
			if tc.valid {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, org.ErrInvalidSettings)
		})
	}
}
