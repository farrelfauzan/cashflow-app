//go:build integration

package payroll_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/farrelfauzan/cashflow-app/services/api/internal/authz"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/member"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/payroll"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/platform/store/dbgen"
)

// kasbon records a kasbon as the admin and expects it to be new.
func (w world) kasbon(t *testing.T, employeeID uuid.UUID, in payroll.KasbonInput) payroll.Kasbon {
	t.Helper()
	if in.RequestID == uuid.Nil {
		in.RequestID = uuid.New()
	}
	k, created, err := w.env.Payroll.CreateKasbon(context.Background(), w.admin, employeeID, in)
	require.NoError(t, err)
	require.True(t, created)
	return k
}

// repay records a cash repayment as the admin and expects it to be new.
func (w world) repay(t *testing.T, employeeID, kasbonID uuid.UUID, amount int64, on time.Time) payroll.Kasbon {
	t.Helper()
	k, created, err := w.env.Payroll.RecordKasbonRepayment(context.Background(), w.admin, employeeID, kasbonID,
		payroll.RepaymentInput{Amount: amount, ReceivedOn: on, RequestID: uuid.New()})
	require.NoError(t, err)
	require.True(t, created)
	return k
}

// adjustment records an adjustment as the admin and expects it to be new.
func (w world) adjustment(t *testing.T, employeeID uuid.UUID, in payroll.AdjustmentInput) payroll.Adjustment {
	t.Helper()
	if in.RequestID == uuid.Nil {
		in.RequestID = uuid.New()
	}
	a, created, err := w.env.Payroll.CreateAdjustment(context.Background(), w.admin, employeeID, in)
	require.NoError(t, err)
	require.True(t, created)
	return a
}

// count returns the rows of the organization in table, read as the app role.
func (w world) count(t *testing.T, table string) int {
	t.Helper()
	var n int
	err := w.env.Store.WithOrgTx(context.Background(), w.org.ID, func(tx pgx.Tx) error {
		// The table name is a constant of the test, not input.
		q := fmt.Sprintf("SELECT count(*) FROM %s", pgx.Identifier{table}.Sanitize())
		return tx.QueryRow(context.Background(), q).Scan(&n)
	})
	require.NoError(t, err)
	return n
}

// ended creates an employee who worked from 1 June to 15 October 2026.
func (w world) ended(t *testing.T) payroll.Employee {
	t.Helper()
	joko := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Pak Joko"}, StartedOn: day(2026, 6, 1), BasePay: 1_800_000})
	_, err := w.env.Payroll.Update(context.Background(), w.admin, joko.ID, payroll.Update{
		Details: payroll.Details{Name: "Pak Joko"}, EndedOn: ptr(day(2026, 10, 15)),
	})
	require.NoError(t, err)
	return joko
}

func requireInputError(t *testing.T, err error, field string) {
	t.Helper()
	var input *payroll.InputError
	require.ErrorAs(t, err, &input)
	require.Equal(t, field, input.Field)
	require.NotEmpty(t, input.Message)
}

func TestCreateAndReadKasbon(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	slamet := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Pak Slamet"}, StartedOn: day(2026, 10, 1), BasePay: 2_000_000})
	budi := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Mas Budi"}, StartedOn: day(2026, 10, 1), BasePay: 1_500_000})

	first := w.kasbon(t, slamet.ID, payroll.KasbonInput{
		Amount: 600_000, Installment: 200_000, GivenOn: day(2026, 10, 10), Method: payroll.MethodCash, Note: "  Biaya sekolah anak  ",
	})

	t.Run("a new kasbon is open with nothing repaid", func(t *testing.T) {
		require.Equal(t, int64(600_000), first.Amount)
		require.Equal(t, int64(200_000), first.Installment)
		require.Equal(t, day(2026, 10, 10), first.GivenOn)
		require.Equal(t, payroll.MethodCash, first.Method)
		require.Equal(t, "Biaya sekolah anak", *first.Note)
		require.Equal(t, int64(0), first.Repaid)
		require.Equal(t, int64(600_000), first.Outstanding)
		require.Equal(t, int64(200_000), first.NextDeduction, "the instalment")
		require.Equal(t, payroll.KasbonOpen, first.Status)
		require.Equal(t, w.org.Admin.Name, *first.RecordedByName)
		require.Empty(t, first.Repayments)
		require.NotNil(t, first.Repayments, "an empty list, not nil")
	})

	second := w.kasbon(t, slamet.ID, payroll.KasbonInput{
		Amount: 300_000, Installment: 300_000, GivenOn: day(2026, 11, 2), Method: payroll.MethodTransfer,
	})
	w.repay(t, slamet.ID, first.ID, 100_000, day(2026, 10, 25))

	t.Run("the list is the latest given first, each with what was repaid", func(t *testing.T) {
		list, err := w.env.Payroll.ListKasbon(ctx, w.supervisor, slamet.ID)
		require.NoError(t, err)
		require.Len(t, list, 2)
		require.Equal(t, second.ID, list[0].ID)
		require.Nil(t, list[0].Note)
		require.Equal(t, int64(300_000), list[0].Outstanding)
		require.Equal(t, int64(300_000), list[0].NextDeduction)
		require.Equal(t, first.ID, list[1].ID)
		require.Equal(t, int64(200_000), list[1].NextDeduction)
		require.Equal(t, int64(100_000), list[1].Repaid)
		require.Equal(t, int64(500_000), list[1].Outstanding)
		require.Equal(t, payroll.KasbonOpen, list[1].Status)
		require.Len(t, list[1].Repayments, 1)
		r := list[1].Repayments[0]
		require.Equal(t, int64(100_000), r.Amount)
		require.Equal(t, payroll.RepaymentCash, r.Kind)
		require.Nil(t, r.PayslipID)
		require.Equal(t, day(2026, 10, 25), r.ReceivedOn)
		require.Equal(t, w.org.Admin.Name, *r.RecordedByName)
	})

	t.Run("an employee without kasbon has an empty list", func(t *testing.T) {
		list, err := w.env.Payroll.ListKasbon(ctx, w.admin, budi.ID)
		require.NoError(t, err)
		require.Empty(t, list)
	})

	t.Run("the employee shows what is left of every kasbon", func(t *testing.T) {
		tests := []struct {
			name           string
			id             uuid.UUID
			want, wantNext int64
		}{
			{"two kasbon, one partly repaid", slamet.ID, 800_000, 500_000},
			{"no kasbon", budi.ID, 0, 0},
		}
		res, err := w.env.Payroll.List(ctx, w.supervisor, payroll.ListQuery{})
		require.NoError(t, err)
		listed := map[uuid.UUID]payroll.Employee{}
		for _, e := range res.Items {
			listed[e.ID] = e
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				got, err := w.env.Payroll.Get(ctx, w.supervisor, tc.id)
				require.NoError(t, err)
				require.Equal(t, tc.want, got.OutstandingKasbon, "Get")
				require.Equal(t, tc.wantNext, got.NextKasbonDeduction, "Get")
				require.Equal(t, tc.want, listed[tc.id].OutstandingKasbon, "List")
				require.Equal(t, tc.wantNext, listed[tc.id].NextKasbonDeduction, "List")
			})
		}
	})

	t.Run("creating is audited as employee:manage", func(t *testing.T) {
		var found bool
		for _, a := range w.env.AuditLog(t, w.org.ID) {
			if a.Action == authz.ActionEmployeeManage && a.Resource == "employee/"+slamet.ID.String() && a.Decision == "allow" {
				found = true
			}
		}
		require.True(t, found)
	})
}

func TestKasbonInputIsChecked(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	slamet := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Pak Slamet"}, StartedOn: day(2026, 10, 1), BasePay: 2_000_000})
	joko := w.ended(t)

	valid := func(change func(*payroll.KasbonInput)) payroll.KasbonInput {
		in := payroll.KasbonInput{
			Amount: 600_000, Installment: 200_000, GivenOn: day(2026, 10, 10), Method: payroll.MethodCash, RequestID: uuid.New(),
		}
		change(&in)
		return in
	}
	tests := []struct {
		name     string
		employee uuid.UUID
		in       payroll.KasbonInput
		field    string
	}{
		{"an amount of zero", slamet.ID, valid(func(in *payroll.KasbonInput) { in.Amount = 0 }), "amount"},
		{"a negative amount", slamet.ID, valid(func(in *payroll.KasbonInput) { in.Amount = -1 }), "amount"},
		{"an installment of zero", slamet.ID, valid(func(in *payroll.KasbonInput) { in.Installment = 0 }), "installment"},
		{"a negative installment", slamet.ID, valid(func(in *payroll.KasbonInput) { in.Installment = -1 }), "installment"},
		{"an installment above the amount", slamet.ID, valid(func(in *payroll.KasbonInput) { in.Installment = 600_001 }), "installment"},
		{"no method", slamet.ID, valid(func(in *payroll.KasbonInput) { in.Method = "" }), "method"},
		{"an unknown method", slamet.ID, valid(func(in *payroll.KasbonInput) { in.Method = "qris" }), "method"},
		{"no date", slamet.ID, valid(func(in *payroll.KasbonInput) { in.GivenOn = time.Time{} }), "givenOn"},
		{"a date after today", slamet.ID, valid(func(in *payroll.KasbonInput) { in.GivenOn = day(2026, 11, 3) }), "givenOn"},
		{"a date before the employee started", slamet.ID, valid(func(in *payroll.KasbonInput) { in.GivenOn = day(2026, 9, 30) }), "givenOn"},
		{"a date after the employee's last day", joko.ID, valid(func(in *payroll.KasbonInput) { in.GivenOn = day(2026, 10, 16) }), "givenOn"},
		{"a note over 500 letters", slamet.ID, valid(func(in *payroll.KasbonInput) { in.Note = strings.Repeat("é", 501) }), "note"},
		{"no request id", slamet.ID, valid(func(in *payroll.KasbonInput) { in.RequestID = uuid.Nil }), "requestId"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := w.env.Payroll.CreateKasbon(ctx, w.admin, tc.employee, tc.in)
			requireInputError(t, err, tc.field)
		})
	}
	require.Zero(t, w.count(t, "kasbon"), "no refused kasbon was saved")

	t.Run("the edges are allowed", func(t *testing.T) {
		edges := []struct {
			name     string
			employee uuid.UUID
			in       payroll.KasbonInput
		}{
			{"given today", slamet.ID, valid(func(in *payroll.KasbonInput) { in.GivenOn = day(2026, 11, 2) })},
			{"given on the start date", slamet.ID, valid(func(in *payroll.KasbonInput) { in.GivenOn = day(2026, 10, 1) })},
			{"given on the last day", joko.ID, valid(func(in *payroll.KasbonInput) { in.GivenOn = day(2026, 10, 15) })},
			{"an installment equal to the amount", slamet.ID, valid(func(in *payroll.KasbonInput) { in.Installment = 600_000 })},
			{"a note of 500 letters", slamet.ID, valid(func(in *payroll.KasbonInput) { in.Note = strings.Repeat("é", 500) })},
		}
		for _, tc := range edges {
			t.Run(tc.name, func(t *testing.T) {
				_, created, err := w.env.Payroll.CreateKasbon(ctx, w.admin, tc.employee, tc.in)
				require.NoError(t, err)
				require.True(t, created)
			})
		}
	})
}

func TestKasbonRequestIDReplay(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	slamet := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Pak Slamet"}, StartedOn: day(2026, 10, 1), BasePay: 2_000_000})
	budi := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Mas Budi"}, StartedOn: day(2026, 10, 1), BasePay: 1_500_000})
	in := payroll.KasbonInput{
		Amount: 600_000, Installment: 200_000, GivenOn: day(2026, 10, 10), Method: payroll.MethodCash, Note: "Berobat", RequestID: uuid.New(),
	}
	first := w.kasbon(t, slamet.ID, in)

	t.Run("the same body answers the kasbon and records nothing", func(t *testing.T) {
		again := in
		again.Note = "  Berobat " // trimmed, so the same
		got, created, err := w.env.Payroll.CreateKasbon(ctx, w.admin, slamet.ID, again)
		require.NoError(t, err)
		require.False(t, created)
		require.Equal(t, first.ID, got.ID)
		require.Equal(t, first.Outstanding, got.Outstanding)
		require.Equal(t, 1, w.count(t, "kasbon"))
	})

	tests := []struct {
		name     string
		employee uuid.UUID
		change   func(*payroll.KasbonInput)
	}{
		{"another amount", slamet.ID, func(in *payroll.KasbonInput) { in.Amount = 700_000 }},
		{"another installment", slamet.ID, func(in *payroll.KasbonInput) { in.Installment = 100_000 }},
		{"another day", slamet.ID, func(in *payroll.KasbonInput) { in.GivenOn = day(2026, 10, 11) }},
		{"another method", slamet.ID, func(in *payroll.KasbonInput) { in.Method = payroll.MethodTransfer }},
		{"another note", slamet.ID, func(in *payroll.KasbonInput) { in.Note = "" }},
		{"another employee", budi.ID, func(*payroll.KasbonInput) {}},
	}
	for _, tc := range tests {
		t.Run(tc.name+" under the same id is refused", func(t *testing.T) {
			again := in
			tc.change(&again)
			_, _, err := w.env.Payroll.CreateKasbon(ctx, w.admin, tc.employee, again)
			require.ErrorIs(t, err, payroll.ErrRequestIDReused)
		})
	}
	require.Equal(t, 1, w.count(t, "kasbon"))
}

func TestKasbonCashRepayments(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	slamet := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Pak Slamet"}, StartedOn: day(2026, 10, 1), BasePay: 2_000_000})
	budi := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Mas Budi"}, StartedOn: day(2026, 10, 1), BasePay: 1_500_000})
	k := w.kasbon(t, slamet.ID, payroll.KasbonInput{Amount: 600_000, Installment: 200_000, GivenOn: day(2026, 10, 10), Method: payroll.MethodCash})
	budiKasbon := w.kasbon(t, budi.ID, payroll.KasbonInput{Amount: 100_000, Installment: 100_000, GivenOn: day(2026, 10, 10), Method: payroll.MethodCash})

	partial := payroll.RepaymentInput{Amount: 250_000, ReceivedOn: day(2026, 10, 20), Note: "Cicil tunai", RequestID: uuid.New()}
	got, created, err := w.env.Payroll.RecordKasbonRepayment(ctx, w.admin, slamet.ID, k.ID, partial)
	require.NoError(t, err)
	require.True(t, created)
	require.Equal(t, int64(250_000), got.Repaid)
	require.Equal(t, int64(350_000), got.Outstanding)
	require.Equal(t, payroll.KasbonOpen, got.Status)
	require.Len(t, got.Repayments, 1)
	require.Equal(t, "Cicil tunai", *got.Repayments[0].Note)

	t.Run("a replayed request answers the kasbon and records nothing", func(t *testing.T) {
		again, created, err := w.env.Payroll.RecordKasbonRepayment(ctx, w.admin, slamet.ID, k.ID, partial)
		require.NoError(t, err)
		require.False(t, created)
		require.Equal(t, int64(350_000), again.Outstanding)
		require.Equal(t, 1, w.count(t, "kasbon_repayment"))
	})

	t.Run("the same request id with another amount is refused", func(t *testing.T) {
		other := partial
		other.Amount = 1
		_, _, err := w.env.Payroll.RecordKasbonRepayment(ctx, w.admin, slamet.ID, k.ID, other)
		require.ErrorIs(t, err, payroll.ErrRequestIDReused)
	})

	tests := []struct {
		name     string
		employee uuid.UUID
		kasbon   uuid.UUID
		in       payroll.RepaymentInput
		wantErr  error
		field    string
	}{
		{"more than what is left", slamet.ID, k.ID, payroll.RepaymentInput{Amount: 350_001, ReceivedOn: day(2026, 10, 21)},
			payroll.ErrRepaymentAboveOutstanding, ""},
		{"a day before the kasbon was given", slamet.ID, k.ID, payroll.RepaymentInput{Amount: 1, ReceivedOn: day(2026, 10, 9)}, nil, "receivedOn"},
		{"a day after today", slamet.ID, k.ID, payroll.RepaymentInput{Amount: 1, ReceivedOn: day(2026, 11, 3)}, nil, "receivedOn"},
		{"no day", slamet.ID, k.ID, payroll.RepaymentInput{Amount: 1}, nil, "receivedOn"},
		{"an amount of zero", slamet.ID, k.ID, payroll.RepaymentInput{ReceivedOn: day(2026, 10, 21)}, nil, "amount"},
		{"a negative amount", slamet.ID, k.ID, payroll.RepaymentInput{Amount: -1, ReceivedOn: day(2026, 10, 21)}, nil, "amount"},
		{"a note over 500 letters", slamet.ID, k.ID, payroll.RepaymentInput{Amount: 1, ReceivedOn: day(2026, 10, 21), Note: strings.Repeat("x", 501)},
			nil, "note"},
		{"another employee's kasbon", slamet.ID, budiKasbon.ID, payroll.RepaymentInput{Amount: 1, ReceivedOn: day(2026, 10, 21)},
			payroll.ErrKasbonNotFound, ""},
		{"an unknown kasbon", slamet.ID, uuid.New(), payroll.RepaymentInput{Amount: 1, ReceivedOn: day(2026, 10, 21)},
			payroll.ErrKasbonNotFound, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.in.RequestID = uuid.New()
			_, _, err := w.env.Payroll.RecordKasbonRepayment(ctx, w.admin, tc.employee, tc.kasbon, tc.in)
			if tc.field != "" {
				requireInputError(t, err, tc.field)
				return
			}
			require.ErrorIs(t, err, tc.wantErr)
		})
	}

	t.Run("no request id", func(t *testing.T) {
		_, _, err := w.env.Payroll.RecordKasbonRepayment(ctx, w.admin, slamet.ID, k.ID, payroll.RepaymentInput{Amount: 1, ReceivedOn: day(2026, 10, 21)})
		requireInputError(t, err, "requestId")
	})
	require.Equal(t, 1, w.count(t, "kasbon_repayment"), "no refused repayment was saved")

	t.Run("repaying the rest makes it paid", func(t *testing.T) {
		paid := w.repay(t, slamet.ID, k.ID, 350_000, day(2026, 11, 2))
		require.Equal(t, int64(600_000), paid.Repaid)
		require.Zero(t, paid.Outstanding)
		require.Equal(t, payroll.KasbonPaid, paid.Status)
		require.Len(t, paid.Repayments, 2)
		require.Equal(t, int64(250_000), paid.Repayments[0].Amount, "the earliest first")
		require.Equal(t, int64(350_000), paid.Repayments[1].Amount)

		_, _, err := w.env.Payroll.RecordKasbonRepayment(ctx, w.admin, slamet.ID, k.ID,
			payroll.RepaymentInput{Amount: 1, ReceivedOn: day(2026, 11, 2), RequestID: uuid.New()})
		require.ErrorIs(t, err, payroll.ErrRepaymentAboveOutstanding, "nothing is left")

		e, err := w.env.Payroll.Get(ctx, w.admin, slamet.ID)
		require.NoError(t, err)
		require.Zero(t, e.OutstandingKasbon)
	})
}

// TestKasbonNextDeduction: the next payslip deducts each open kasbon's instalment, or what is left
// of it when less, and nothing for a paid one.
func TestKasbonNextDeduction(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	slamet := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Pak Slamet"}, StartedOn: day(2026, 10, 1), BasePay: 2_000_000})
	big := w.kasbon(t, slamet.ID, payroll.KasbonInput{Amount: 500_000, Installment: 200_000, GivenOn: day(2026, 10, 10), Method: payroll.MethodCash})
	w.kasbon(t, slamet.ID, payroll.KasbonInput{Amount: 300_000, Installment: 100_000, GivenOn: day(2026, 10, 12), Method: payroll.MethodCash})

	left := w.repay(t, slamet.ID, big.ID, 350_000, day(2026, 10, 20))
	require.Equal(t, int64(150_000), left.NextDeduction, "what is left, below the instalment")
	e, err := w.env.Payroll.Get(ctx, w.admin, slamet.ID)
	require.NoError(t, err)
	require.Equal(t, int64(450_000), e.OutstandingKasbon)
	require.Equal(t, int64(250_000), e.NextKasbonDeduction)

	paid := w.repay(t, slamet.ID, big.ID, 150_000, day(2026, 10, 21))
	require.Zero(t, paid.NextDeduction)
	e, err = w.env.Payroll.Get(ctx, w.admin, slamet.ID)
	require.NoError(t, err)
	require.Equal(t, int64(100_000), e.NextKasbonDeduction, "only the open one")
}

// TestKasbonRepaymentTrigger: the database refuses a repayment above what is left even when the
// service is bypassed.
func TestKasbonRepaymentTrigger(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	slamet := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Pak Slamet"}, StartedOn: day(2026, 10, 1), BasePay: 2_000_000})
	fresh := w.kasbon(t, slamet.ID, payroll.KasbonInput{Amount: 600_000, Installment: 200_000, GivenOn: day(2026, 10, 10), Method: payroll.MethodCash})
	partly := w.kasbon(t, slamet.ID, payroll.KasbonInput{Amount: 600_000, Installment: 200_000, GivenOn: day(2026, 10, 10), Method: payroll.MethodCash})
	w.repay(t, slamet.ID, partly.ID, 500_000, day(2026, 10, 20))

	insert := func(kasbonID uuid.UUID, amount int64) error {
		return w.env.Store.WithOrgTx(ctx, w.org.ID, func(tx pgx.Tx) error {
			_, err := dbgen.New(tx).InsertKasbonCashRepayment(ctx, dbgen.InsertKasbonCashRepaymentParams{
				ID: uuid.New(), OrganizationID: w.org.ID, KasbonID: kasbonID, Amount: amount, ReceivedOn: day(2026, 10, 21),
				RequestID: uuid.NullUUID{UUID: uuid.New(), Valid: true}, RecordedByStaffUserID: w.org.Admin.UserID,
			})
			return err
		})
	}
	tests := []struct {
		name   string
		kasbon uuid.UUID
		amount int64
	}{
		{"more than the whole amount", fresh.ID, 600_001},
		{"more than what is left after a repayment", partly.ID, 100_001},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := insert(tc.kasbon, tc.amount)
			var pgErr *pgconn.PgError
			require.True(t, errors.As(err, &pgErr), "expected a Postgres error, got %v", err)
			require.Equal(t, "23514", pgErr.Code, "expected a check violation")
			require.Equal(t, "kasbon_repayment_within_amount", pgErr.ConstraintName)
		})
	}

	t.Run("exactly what is left goes through", func(t *testing.T) {
		require.NoError(t, insert(partly.ID, 100_000))
		require.NoError(t, insert(fresh.ID, 600_000))
	})
}

// TestConcurrentKasbonRepayments: two repayments of the same kasbon that each fit alone but not
// together never both go through, through the service or straight into the table.
func TestConcurrentKasbonRepayments(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	slamet := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Pak Slamet"}, StartedOn: day(2026, 10, 1), BasePay: 2_000_000})

	t.Run("through the service, one is refused", func(t *testing.T) {
		k := w.kasbon(t, slamet.ID, payroll.KasbonInput{Amount: 600_000, Installment: 200_000, GivenOn: day(2026, 10, 10), Method: payroll.MethodCash})
		errs := make(chan error, 2)
		for range 2 {
			go func() {
				_, _, err := w.env.Payroll.RecordKasbonRepayment(ctx, w.admin, slamet.ID, k.ID,
					payroll.RepaymentInput{Amount: 400_000, ReceivedOn: day(2026, 10, 20), RequestID: uuid.New()})
				errs <- err
			}()
		}
		var refused int
		for range 2 {
			if err := <-errs; err != nil {
				require.ErrorIs(t, err, payroll.ErrRepaymentAboveOutstanding)
				refused++
			}
		}
		require.Equal(t, 1, refused)
		list, err := w.env.Payroll.ListKasbon(ctx, w.admin, slamet.ID)
		require.NoError(t, err)
		for _, got := range list {
			if got.ID == k.ID {
				require.Equal(t, int64(400_000), got.Repaid)
			}
		}
	})

	t.Run("straight into the table, the trigger waits for the first and refuses the second", func(t *testing.T) {
		k := w.kasbon(t, slamet.ID, payroll.KasbonInput{Amount: 600_000, Installment: 200_000, GivenOn: day(2026, 10, 10), Method: payroll.MethodCash})
		insert := func(tx pgx.Tx) error {
			_, err := dbgen.New(tx).InsertKasbonCashRepayment(ctx, dbgen.InsertKasbonCashRepaymentParams{
				ID: uuid.New(), OrganizationID: w.org.ID, KasbonID: k.ID, Amount: 400_000, ReceivedOn: day(2026, 10, 21),
				RequestID: uuid.NullUUID{UUID: uuid.New(), Valid: true}, RecordedByStaffUserID: w.org.Admin.UserID,
			})
			return err
		}
		inserted, release, firstDone := make(chan struct{}), make(chan struct{}), make(chan error, 1)
		go func() {
			firstDone <- w.env.Store.WithOrgTx(ctx, w.org.ID, func(tx pgx.Tx) error {
				if err := insert(tx); err != nil {
					return err
				}
				close(inserted)
				<-release // hold the employee lock until the second insert waits on it
				return nil
			})
		}()
		<-inserted
		secondDone := make(chan error, 1)
		go func() {
			secondDone <- w.env.Store.WithOrgTx(ctx, w.org.ID, insert)
		}()
		require.Eventually(t, func() bool { return w.lockWaits(t) > 0 }, 10*time.Second, 20*time.Millisecond,
			"the second insert waits for the first one's lock")
		close(release)
		require.NoError(t, <-firstDone)
		err := <-secondDone
		var pgErr *pgconn.PgError
		require.True(t, errors.As(err, &pgErr), "expected a Postgres error, got %v", err)
		require.Equal(t, "23514", pgErr.Code)
		require.Equal(t, "kasbon_repayment_within_amount", pgErr.ConstraintName)
	})
}

// lockWaits counts the database sessions waiting for a row lock.
func (w world) lockWaits(t *testing.T) int {
	t.Helper()
	var n int
	err := w.env.Store.WithOrgTx(context.Background(), w.org.ID, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(),
			`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`).Scan(&n)
	})
	require.NoError(t, err)
	return n
}

// TestKasbonAndAdjustmentTablesAreAppendOnly: the app role cannot change or remove kasbon,
// repayments, adjustments or voids.
func TestKasbonAndAdjustmentTablesAreAppendOnly(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	slamet := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Pak Slamet"}, StartedOn: day(2026, 10, 1), BasePay: 2_000_000})
	k := w.kasbon(t, slamet.ID, payroll.KasbonInput{Amount: 600_000, Installment: 200_000, GivenOn: day(2026, 10, 10), Method: payroll.MethodCash})
	w.repay(t, slamet.ID, k.ID, 100_000, day(2026, 10, 20))
	a := w.adjustment(t, slamet.ID, payroll.AdjustmentInput{Month: day(2026, 11, 1), Kind: payroll.AdjustmentBonus, Amount: 100_000, Note: "Bonus"})
	_, err := w.env.Payroll.VoidAdjustment(ctx, w.admin, slamet.ID, a.ID, "Salah input")
	require.NoError(t, err)

	tests := []struct {
		name string
		stmt string
	}{
		{"update a kasbon", "UPDATE kasbon SET amount = 1"},
		{"delete a kasbon", "DELETE FROM kasbon"},
		{"truncate kasbon", "TRUNCATE kasbon CASCADE"},
		{"update a repayment", "UPDATE kasbon_repayment SET amount = 1"},
		{"delete a repayment", "DELETE FROM kasbon_repayment"},
		{"truncate repayments", "TRUNCATE kasbon_repayment"},
		{"update an adjustment", "UPDATE payroll_adjustment SET amount = 1"},
		{"delete an adjustment", "DELETE FROM payroll_adjustment"},
		{"truncate adjustments", "TRUNCATE payroll_adjustment CASCADE"},
		{"update a void", "UPDATE payroll_adjustment_void SET reason = 'lain'"},
		{"delete a void", "DELETE FROM payroll_adjustment_void"},
		{"truncate voids", "TRUNCATE payroll_adjustment_void"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := w.env.Store.WithOrgTx(ctx, w.org.ID, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, tc.stmt)
				return err
			})
			var pgErr *pgconn.PgError
			require.True(t, errors.As(err, &pgErr), "expected a Postgres error, got %v", err)
			require.Equal(t, "42501", pgErr.Code, "expected insufficient_privilege")
		})
	}
}

func TestPayrollAdjustments(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	slamet := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Pak Slamet"}, StartedOn: day(2026, 10, 1), BasePay: 2_000_000})
	budi := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Mas Budi"}, StartedOn: day(2026, 10, 1), BasePay: 1_500_000})

	overtime := w.adjustment(t, slamet.ID, payroll.AdjustmentInput{
		Month: day(2026, 11, 17), Kind: payroll.AdjustmentOvertime, Amount: 150_000, Note: "  Lembur jaga malam  ",
	})
	require.Equal(t, day(2026, 11, 1), overtime.Month, "any day stands for its month")
	require.Equal(t, "Lembur jaga malam", overtime.Note)
	require.Equal(t, w.org.Admin.Name, *overtime.RecordedByName)
	require.Nil(t, overtime.Void)
	require.Equal(t, []string{payroll.ActionVoid}, overtime.AllowedActions, "the admin may void it")
	bonus := w.adjustment(t, slamet.ID, payroll.AdjustmentInput{Month: day(2026, 11, 1), Kind: payroll.AdjustmentBonus, Amount: 250_000, Note: "Bonus target"})
	deduction := w.adjustment(t, slamet.ID, payroll.AdjustmentInput{Month: day(2026, 11, 1), Kind: payroll.AdjustmentDeduction, Amount: 50_000, Note: "Pecah gelas"})
	w.adjustment(t, budi.ID, payroll.AdjustmentInput{Month: day(2026, 11, 1), Kind: payroll.AdjustmentBonus, Amount: 75_000, Note: "Bonus"})

	t.Run("the month's list is the earliest recorded first", func(t *testing.T) {
		list, err := w.env.Payroll.ListAdjustments(ctx, w.supervisor, slamet.ID, day(2026, 11, 30))
		require.NoError(t, err)
		var ids []uuid.UUID
		var kinds []string
		for _, a := range list {
			ids = append(ids, a.ID)
			kinds = append(kinds, a.Kind)
		}
		require.Equal(t, []uuid.UUID{overtime.ID, bonus.ID, deduction.ID}, ids)
		require.Equal(t, []string{payroll.AdjustmentOvertime, payroll.AdjustmentBonus, payroll.AdjustmentDeduction}, kinds)
		require.Equal(t, []int64{150_000, 250_000, 50_000}, []int64{list[0].Amount, list[1].Amount, list[2].Amount})
		for _, a := range list {
			require.Empty(t, a.AllowedActions, "the Supervisor may not void")
			require.NotNil(t, a.AllowedActions)
		}
	})

	t.Run("another month's list is empty", func(t *testing.T) {
		list, err := w.env.Payroll.ListAdjustments(ctx, w.admin, slamet.ID, day(2026, 10, 1))
		require.NoError(t, err)
		require.Empty(t, list)
	})

	t.Run("listing without a month names it", func(t *testing.T) {
		_, err := w.env.Payroll.ListAdjustments(ctx, w.admin, slamet.ID, time.Time{})
		requireInputError(t, err, "month")
	})
}

func TestPayrollAdjustmentInputIsChecked(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	slamet := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Pak Slamet"}, StartedOn: day(2026, 10, 1), BasePay: 2_000_000})
	joko := w.ended(t)

	valid := func(change func(*payroll.AdjustmentInput)) payroll.AdjustmentInput {
		in := payroll.AdjustmentInput{Month: day(2026, 11, 1), Kind: payroll.AdjustmentOvertime, Amount: 100_000, Note: "Lembur", RequestID: uuid.New()}
		change(&in)
		return in
	}
	tests := []struct {
		name     string
		employee uuid.UUID
		in       payroll.AdjustmentInput
		field    string
	}{
		{"no month", slamet.ID, valid(func(in *payroll.AdjustmentInput) { in.Month = time.Time{} }), "month"},
		{"a month before the start month", slamet.ID, valid(func(in *payroll.AdjustmentInput) { in.Month = day(2026, 9, 1) }), "month"},
		{"a month after the end month", joko.ID, valid(func(in *payroll.AdjustmentInput) { in.Month = day(2026, 11, 1) }), "month"},
		{"a month after next month", slamet.ID, valid(func(in *payroll.AdjustmentInput) { in.Month = day(2027, 1, 1) }), "month"},
		{"no kind", slamet.ID, valid(func(in *payroll.AdjustmentInput) { in.Kind = "" }), "kind"},
		{"an unknown kind", slamet.ID, valid(func(in *payroll.AdjustmentInput) { in.Kind = "kasbon" }), "kind"},
		{"an amount of zero", slamet.ID, valid(func(in *payroll.AdjustmentInput) { in.Amount = 0 }), "amount"},
		{"a negative amount", slamet.ID, valid(func(in *payroll.AdjustmentInput) { in.Amount = -50_000 }), "amount"},
		{"an amount above the limit", slamet.ID, valid(func(in *payroll.AdjustmentInput) { in.Amount = payroll.MaxBasePay + 1 }), "amount"},
		{"an empty note", slamet.ID, valid(func(in *payroll.AdjustmentInput) { in.Note = "" }), "note"},
		{"a blank note", slamet.ID, valid(func(in *payroll.AdjustmentInput) { in.Note = " \t " }), "note"},
		{"a note over 500 letters", slamet.ID, valid(func(in *payroll.AdjustmentInput) { in.Note = strings.Repeat("é", 501) }), "note"},
		{"no request id", slamet.ID, valid(func(in *payroll.AdjustmentInput) { in.RequestID = uuid.Nil }), "requestId"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := w.env.Payroll.CreateAdjustment(ctx, w.admin, tc.employee, tc.in)
			requireInputError(t, err, tc.field)
		})
	}
	require.Zero(t, w.count(t, "payroll_adjustment"), "no refused adjustment was saved")

	t.Run("the edges are allowed", func(t *testing.T) {
		edges := []struct {
			name     string
			employee uuid.UUID
			month    time.Time
		}{
			{"next month", slamet.ID, day(2026, 12, 1)},
			{"the start month", slamet.ID, day(2026, 10, 1)},
			{"the month of the last day", joko.ID, day(2026, 10, 1)},
		}
		for _, tc := range edges {
			t.Run(tc.name, func(t *testing.T) {
				_, created, err := w.env.Payroll.CreateAdjustment(ctx, w.admin, tc.employee,
					valid(func(in *payroll.AdjustmentInput) { in.Month = tc.month }))
				require.NoError(t, err)
				require.True(t, created)
			})
		}
	})
}

func TestPayrollAdjustmentRequestIDReplay(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	slamet := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Pak Slamet"}, StartedOn: day(2026, 10, 1), BasePay: 2_000_000})
	budi := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Mas Budi"}, StartedOn: day(2026, 10, 1), BasePay: 1_500_000})
	in := payroll.AdjustmentInput{Month: day(2026, 11, 1), Kind: payroll.AdjustmentOvertime, Amount: 150_000, Note: "Lembur", RequestID: uuid.New()}
	first := w.adjustment(t, slamet.ID, in)

	t.Run("the same body answers the adjustment and records nothing", func(t *testing.T) {
		again := in
		again.Month = day(2026, 11, 20) // the same month
		got, created, err := w.env.Payroll.CreateAdjustment(ctx, w.admin, slamet.ID, again)
		require.NoError(t, err)
		require.False(t, created)
		require.Equal(t, first.ID, got.ID)
		require.Equal(t, 1, w.count(t, "payroll_adjustment"))
	})

	tests := []struct {
		name     string
		employee uuid.UUID
		change   func(*payroll.AdjustmentInput)
	}{
		{"another month", slamet.ID, func(in *payroll.AdjustmentInput) { in.Month = day(2026, 10, 1) }},
		{"another kind", slamet.ID, func(in *payroll.AdjustmentInput) { in.Kind = payroll.AdjustmentBonus }},
		{"another amount", slamet.ID, func(in *payroll.AdjustmentInput) { in.Amount = 1 }},
		{"another note", slamet.ID, func(in *payroll.AdjustmentInput) { in.Note = "Lembur lagi" }},
		{"another employee", budi.ID, func(*payroll.AdjustmentInput) {}},
	}
	for _, tc := range tests {
		t.Run(tc.name+" under the same id is refused", func(t *testing.T) {
			again := in
			tc.change(&again)
			_, _, err := w.env.Payroll.CreateAdjustment(ctx, w.admin, tc.employee, again)
			require.ErrorIs(t, err, payroll.ErrRequestIDReused)
		})
	}
	require.Equal(t, 1, w.count(t, "payroll_adjustment"))
}

func TestVoidPayrollAdjustment(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	slamet := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Pak Slamet"}, StartedOn: day(2026, 10, 1), BasePay: 2_000_000})
	budi := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Mas Budi"}, StartedOn: day(2026, 10, 1), BasePay: 1_500_000})
	wrong := w.adjustment(t, slamet.ID, payroll.AdjustmentInput{Month: day(2026, 11, 1), Kind: payroll.AdjustmentBonus, Amount: 500_000, Note: "Bonus"})
	kept := w.adjustment(t, slamet.ID, payroll.AdjustmentInput{Month: day(2026, 11, 1), Kind: payroll.AdjustmentOvertime, Amount: 100_000, Note: "Lembur"})
	budis := w.adjustment(t, budi.ID, payroll.AdjustmentInput{Month: day(2026, 11, 1), Kind: payroll.AdjustmentBonus, Amount: 75_000, Note: "Bonus"})

	t.Run("bad input", func(t *testing.T) {
		tests := []struct {
			name   string
			reason string
		}{
			{"an empty reason", ""},
			{"a blank reason", "   "},
			{"a reason over 500 letters", strings.Repeat("é", 501)},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				_, err := w.env.Payroll.VoidAdjustment(ctx, w.admin, slamet.ID, wrong.ID, tc.reason)
				requireInputError(t, err, "reason")
			})
		}
	})

	t.Run("another employee's or an unknown adjustment is not found", func(t *testing.T) {
		for name, id := range map[string]uuid.UUID{"another employee's": budis.ID, "unknown": uuid.New()} {
			_, err := w.env.Payroll.VoidAdjustment(ctx, w.admin, slamet.ID, id, "Salah input")
			require.ErrorIs(t, err, payroll.ErrAdjustmentNotFound, name)
		}
	})

	t.Run("voiding keeps the row with its void", func(t *testing.T) {
		got, err := w.env.Payroll.VoidAdjustment(ctx, w.admin, slamet.ID, wrong.ID, "  Salah input, seharusnya Rp50.000  ")
		require.NoError(t, err)
		require.NotNil(t, got.Void)
		require.Equal(t, "Salah input, seharusnya Rp50.000", got.Void.Reason)
		require.Equal(t, w.org.Admin.Name, *got.Void.VoidedByName)
		require.False(t, got.Void.VoidedAt.IsZero())
		require.Equal(t, int64(500_000), got.Amount)
		require.Empty(t, got.AllowedActions, "a voided one cannot be voided again")

		mine, err := w.env.Payroll.ListAdjustments(ctx, w.admin, slamet.ID, day(2026, 11, 1))
		require.NoError(t, err)
		require.Empty(t, mine[0].AllowedActions)
		require.Equal(t, []string{payroll.ActionVoid}, mine[1].AllowedActions)

		list, err := w.env.Payroll.ListAdjustments(ctx, w.supervisor, slamet.ID, day(2026, 11, 1))
		require.NoError(t, err)
		require.Len(t, list, 2)
		require.Equal(t, wrong.ID, list[0].ID)
		require.NotNil(t, list[0].Void)
		require.Equal(t, "Salah input, seharusnya Rp50.000", list[0].Void.Reason)
		require.Equal(t, kept.ID, list[1].ID)
		require.Nil(t, list[1].Void)
	})

	t.Run("a second void is refused", func(t *testing.T) {
		_, err := w.env.Payroll.VoidAdjustment(ctx, w.admin, slamet.ID, wrong.ID, "Lagi")
		require.ErrorIs(t, err, payroll.ErrAdjustmentVoided)
		require.Equal(t, 1, w.count(t, "payroll_adjustment_void"))
	})
}

func TestKasbonAndAdjustmentAuthorization(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	slamet := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Pak Slamet"}, StartedOn: day(2026, 10, 1), BasePay: 2_000_000})
	k := w.kasbon(t, slamet.ID, payroll.KasbonInput{Amount: 600_000, Installment: 200_000, GivenOn: day(2026, 10, 10), Method: payroll.MethodCash})
	a := w.adjustment(t, slamet.ID, payroll.AdjustmentInput{Month: day(2026, 11, 1), Kind: payroll.AdjustmentBonus, Amount: 100_000, Note: "Bonus"})
	// An admin limited to Kos Melati: employees are organization-wide, so this admin gets nothing.
	joko, err := w.env.Members.Invite(ctx, w.admin, member.Invite{
		Phone: "0812-7110-0018", Name: "Mas Joko", Roles: []member.RoleGrant{{Role: authz.RoleAdmin, PropertyID: w.melati.ID}},
	})
	require.NoError(t, err)
	limited := w.env.Principal(t, w.org.ID, joko.UserID)

	calls := map[string]func(p authz.Principal) error{
		"list kasbon": func(p authz.Principal) error {
			_, err := w.env.Payroll.ListKasbon(ctx, p, slamet.ID)
			return err
		},
		"list adjustments": func(p authz.Principal) error {
			_, err := w.env.Payroll.ListAdjustments(ctx, p, slamet.ID, day(2026, 11, 1))
			return err
		},
		"create kasbon": func(p authz.Principal) error {
			_, _, err := w.env.Payroll.CreateKasbon(ctx, p, slamet.ID, payroll.KasbonInput{
				Amount: 100_000, Installment: 100_000, GivenOn: day(2026, 10, 10), Method: payroll.MethodCash, RequestID: uuid.New(),
			})
			return err
		},
		"record repayment": func(p authz.Principal) error {
			_, _, err := w.env.Payroll.RecordKasbonRepayment(ctx, p, slamet.ID, k.ID, payroll.RepaymentInput{
				Amount: 1, ReceivedOn: day(2026, 10, 20), RequestID: uuid.New(),
			})
			return err
		},
		"create adjustment": func(p authz.Principal) error {
			_, _, err := w.env.Payroll.CreateAdjustment(ctx, p, slamet.ID, payroll.AdjustmentInput{
				Month: day(2026, 11, 1), Kind: payroll.AdjustmentOvertime, Amount: 1, Note: "Lembur", RequestID: uuid.New(),
			})
			return err
		},
		"void adjustment": func(p authz.Principal) error {
			_, err := w.env.Payroll.VoidAdjustment(ctx, p, slamet.ID, a.ID, "Salah input")
			return err
		},
	}
	reads := map[string]bool{"list kasbon": true, "list adjustments": true}
	who := []struct {
		name string
		p    authz.Principal
		read bool
	}{
		{"supervisor", w.supervisor, true},
		{"karyawan", w.karyawan, false},
		{"admin limited to a property", limited, false},
	}
	for _, pr := range who {
		for name, call := range calls {
			t.Run(pr.name+" "+name, func(t *testing.T) {
				err := call(pr.p)
				if reads[name] && pr.read {
					require.NoError(t, err)
					return
				}
				require.ErrorIs(t, err, authz.ErrForbidden)
			})
		}
	}

	t.Run("a denied change writes no row", func(t *testing.T) {
		require.Equal(t, 1, w.count(t, "kasbon"))
		require.Equal(t, 0, w.count(t, "kasbon_repayment"))
		require.Equal(t, 1, w.count(t, "payroll_adjustment"))
		require.Equal(t, 0, w.count(t, "payroll_adjustment_void"))
	})

	t.Run("a denial is audited", func(t *testing.T) {
		var denied int
		for _, a := range w.env.AuditLog(t, w.org.ID) {
			if a.Decision == "deny" && a.Action == authz.ActionEmployeeManage && a.ActorStaffUserID.UUID == w.org.Supervisor.UserID {
				denied++
			}
		}
		require.Equal(t, 4, denied, "create kasbon, repayment, create adjustment and void")
	})
}

func TestKasbonAndAdjustmentsOfAnUnknownEmployee(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	slamet := w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Pak Slamet"}, StartedOn: day(2026, 10, 1), BasePay: 2_000_000})
	k := w.kasbon(t, slamet.ID, payroll.KasbonInput{Amount: 600_000, Installment: 200_000, GivenOn: day(2026, 10, 10), Method: payroll.MethodCash})
	a := w.adjustment(t, slamet.ID, payroll.AdjustmentInput{Month: day(2026, 11, 1), Kind: payroll.AdjustmentBonus, Amount: 100_000, Note: "Bonus"})

	for _, emp := range []struct {
		name string
		p    func() authz.Principal
		id   uuid.UUID
	}{
		{"an unknown employee", func() authz.Principal { return w.admin }, uuid.New()},
		{"an employee of another organization, asked by its admin", func() authz.Principal { return w.otherAdmin }, slamet.ID},
	} {
		tests := []struct {
			name string
			call func(p authz.Principal, id uuid.UUID) error
		}{
			{"list kasbon", func(p authz.Principal, id uuid.UUID) error {
				_, err := w.env.Payroll.ListKasbon(ctx, p, id)
				return err
			}},
			{"create kasbon", func(p authz.Principal, id uuid.UUID) error {
				_, _, err := w.env.Payroll.CreateKasbon(ctx, p, id, payroll.KasbonInput{
					Amount: 100_000, Installment: 100_000, GivenOn: day(2026, 10, 10), Method: payroll.MethodCash, RequestID: uuid.New(),
				})
				return err
			}},
			{"record repayment", func(p authz.Principal, id uuid.UUID) error {
				_, _, err := w.env.Payroll.RecordKasbonRepayment(ctx, p, id, k.ID, payroll.RepaymentInput{
					Amount: 1, ReceivedOn: day(2026, 10, 20), RequestID: uuid.New(),
				})
				return err
			}},
			{"list adjustments", func(p authz.Principal, id uuid.UUID) error {
				_, err := w.env.Payroll.ListAdjustments(ctx, p, id, day(2026, 11, 1))
				return err
			}},
			{"create adjustment", func(p authz.Principal, id uuid.UUID) error {
				_, _, err := w.env.Payroll.CreateAdjustment(ctx, p, id, payroll.AdjustmentInput{
					Month: day(2026, 11, 1), Kind: payroll.AdjustmentOvertime, Amount: 1, Note: "Lembur", RequestID: uuid.New(),
				})
				return err
			}},
			{"void adjustment", func(p authz.Principal, id uuid.UUID) error {
				_, err := w.env.Payroll.VoidAdjustment(ctx, p, id, a.ID, "Salah input")
				return err
			}},
		}
		for _, tc := range tests {
			t.Run(emp.name+" "+tc.name, func(t *testing.T) {
				require.ErrorIs(t, tc.call(emp.p(), emp.id), payroll.ErrNotFound)
			})
		}
	}
	require.Equal(t, 1, w.count(t, "kasbon"))
	require.Equal(t, 0, w.count(t, "kasbon_repayment"))
	require.Equal(t, 1, w.count(t, "payroll_adjustment"))
	require.Equal(t, 0, w.count(t, "payroll_adjustment_void"))
}
