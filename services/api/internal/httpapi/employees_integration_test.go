//go:build integration

package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/farrelfauzan/cashflow-app/services/api/internal/httpapi"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/httpapi/apigen"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/testenv"
)

// TestEmployeesOverHTTP covers the six employee endpoints: their status codes, error codes and
// fields, and the shapes the web relies on. The clock reads 2 November 2026 in Jakarta.
func TestEmployeesOverHTTP(t *testing.T) {
	env := testenv.New(t)
	o := env.CreateOrg(t, "Griya Sejahtera", "0812741")
	srv := httptest.NewServer(httpapi.New(httpapi.Deps{
		Log: env.Log, DB: env.Store, Auth: env.Auth, Authz: env.Authz, Members: env.Members,
		Properties: env.Properties, Tenants: env.Tenants, Payroll: env.Payroll,
		CookieSecure: false, AllowedOrigins: []string{origin},
	}).Handler())
	t.Cleanup(srv.Close)

	orgPath := "/api/orgs/" + o.ID.String()
	admin := newClient(t, srv.URL)
	admin.signIn(env, o.Admin.Phone)
	supervisor := newClient(t, srv.URL)
	supervisor.signIn(env, o.Supervisor.Phone)
	karyawan := newClient(t, srv.URL)
	karyawan.signIn(env, o.Karyawan.Phone)
	karyawanMember := env.Principal(t, o.ID, o.Karyawan.UserID).MembershipID

	requireError := func(t *testing.T, resp result, body []byte, status int, code, field string) {
		t.Helper()
		require.Equal(t, status, resp.StatusCode, string(body))
		e := decode[apigen.Error](t, body).Error
		require.Equal(t, code, e.Code)
		if field == "" {
			require.Nil(t, e.Field)
		} else {
			require.NotNil(t, e.Field, string(body))
			require.Equal(t, field, *e.Field)
		}
		require.NotEmpty(t, e.Message)
	}

	resp, body := admin.do(http.MethodPost, orgPath+"/employees", map[string]any{
		"name": "Mas Dimas", "phone": "0812 7410 9001", "jobTitle": "Penagih", "membershipId": karyawanMember,
		"commissionEligible": true, "startedOn": "2026-10-01", "basePay": 1_500_000,
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode, string(body))
	dimas := decode[apigen.Employee](t, body)
	require.Equal(t, "+6281274109001", *dimas.Phone)
	require.Equal(t, apigen.EmployeeStatus("active"), dimas.Status)
	require.Equal(t, int64(1_500_000), *dimas.CurrentBasePay)
	require.Equal(t, o.Karyawan.Name, *dimas.MemberName)
	require.Contains(t, string(body), `"startedOn":"2026-10-01"`)
	employeePath := orgPath + "/employees/" + dimas.Id.String()

	t.Run("createEmployee", func(t *testing.T) {
		tests := []struct {
			name   string
			body   any
			status int
			code   string
			field  string
		}{
			{"a member already linked", map[string]any{"name": "Dimas", "membershipId": karyawanMember, "startedOn": "2026-10-01", "basePay": 1},
				http.StatusConflict, "employee_membership_taken", "membershipId"},
			{"a blank name", map[string]any{"name": " ", "startedOn": "2026-10-01", "basePay": 1}, http.StatusBadRequest, "invalid_input", "name"},
			{"a bad phone", map[string]any{"name": "Pak Joko", "phone": "123", "startedOn": "2026-10-01", "basePay": 1},
				http.StatusBadRequest, "invalid_input", "phone"},
			{"commission without a member", map[string]any{"name": "Pak Joko", "commissionEligible": true, "startedOn": "2026-10-01", "basePay": 1},
				http.StatusBadRequest, "invalid_input", "commissionEligible"},
			{"an unknown property", map[string]any{"name": "Pak Joko", "propertyId": uuid.New(), "startedOn": "2026-10-01", "basePay": 1},
				http.StatusBadRequest, "invalid_input", "propertyId"},
			{"an unknown member", map[string]any{"name": "Pak Joko", "membershipId": uuid.New(), "startedOn": "2026-10-01", "basePay": 1},
				http.StatusBadRequest, "invalid_input", "membershipId"},
			{"no base pay", map[string]any{"name": "Pak Joko", "startedOn": "2026-10-01"}, http.StatusBadRequest, "invalid_input", "basePay"},
			{"a negative base pay", map[string]any{"name": "Pak Joko", "startedOn": "2026-10-01", "basePay": -1},
				http.StatusBadRequest, "invalid_input", "basePay"},
			{"no start date", map[string]any{"name": "Pak Joko", "basePay": 1}, http.StatusBadRequest, "invalid_input", "startedOn"},
			{"an unknown field", map[string]any{"name": "Pak Joko", "startedOn": "2026-10-01", "basePay": 1, "salary": 1},
				http.StatusBadRequest, "invalid_json", ""},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				resp, body := admin.do(http.MethodPost, orgPath+"/employees", tc.body)
				requireError(t, resp, body, tc.status, tc.code, tc.field)
			})
		}

		resp, body := karyawan.do(http.MethodPost, orgPath+"/employees", map[string]any{"name": "Pak Joko", "startedOn": "2026-10-01", "basePay": 1})
		requireError(t, resp, body, http.StatusForbidden, "forbidden", "")
		resp, body = supervisor.do(http.MethodPost, orgPath+"/employees", map[string]any{"name": "Pak Joko", "startedOn": "2026-10-01", "basePay": 1})
		requireError(t, resp, body, http.StatusForbidden, "forbidden", "")
		resp, body = admin.do(http.MethodPost, orgPath+"/employees", map[string]any{"name": "Pak Slamet", "jobTitle": "Penjaga", "startedOn": "2026-01-05", "basePay": 0})
		require.Equal(t, http.StatusCreated, resp.StatusCode, string(body))
	})

	t.Run("listEmployees", func(t *testing.T) {
		resp, body := supervisor.do(http.MethodGet, orgPath+"/employees?sort=-startedOn&pageSize=1", nil)
		require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
		page := decode[apigen.EmployeePage](t, body)
		require.Equal(t, 2, page.Total)
		require.Equal(t, 1, page.PageSize)
		require.Len(t, page.Items, 1)
		require.Equal(t, "Mas Dimas", page.Items[0].Name)

		resp, body = admin.do(http.MethodGet, orgPath+"/employees?q=penjaga&status=active", nil)
		require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
		page = decode[apigen.EmployeePage](t, body)
		require.Len(t, page.Items, 1)
		require.Equal(t, "Pak Slamet", page.Items[0].Name)

		for _, tc := range []struct{ query, field string }{
			{"sort=createdAt", "sort"}, {"status=upcoming", "status"}, {"propertyId=melati", "propertyId"},
			{"pageSize=101", "pageSize"}, {"page=0", "page"},
		} {
			resp, body := admin.do(http.MethodGet, orgPath+"/employees?"+tc.query, nil)
			requireError(t, resp, body, http.StatusBadRequest, "invalid_input", tc.field)
		}
		resp, body = karyawan.do(http.MethodGet, orgPath+"/employees", nil)
		requireError(t, resp, body, http.StatusForbidden, "forbidden", "")
	})

	t.Run("getEmployee", func(t *testing.T) {
		resp, body := supervisor.do(http.MethodGet, employeePath, nil)
		require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
		require.Equal(t, dimas.Id, decode[apigen.Employee](t, body).Id)
		resp, body = admin.do(http.MethodGet, orgPath+"/employees/"+uuid.NewString(), nil)
		requireError(t, resp, body, http.StatusNotFound, "employee_not_found", "")
		resp, body = admin.do(http.MethodGet, orgPath+"/employees/bukan-id", nil)
		requireError(t, resp, body, http.StatusNotFound, "employee_not_found", "")
		resp, body = karyawan.do(http.MethodGet, employeePath, nil)
		requireError(t, resp, body, http.StatusForbidden, "forbidden", "")
	})

	t.Run("updateEmployee", func(t *testing.T) {
		resp, body := admin.do(http.MethodPut, employeePath, map[string]any{
			"name": "Mas Dimas Saputra", "jobTitle": "Penagih", "membershipId": karyawanMember,
			"commissionEligible": true, "endedOn": "2026-10-31",
		})
		require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
		got := decode[apigen.Employee](t, body)
		require.Equal(t, "Mas Dimas Saputra", got.Name)
		require.Equal(t, apigen.EmployeeStatus("ended"), got.Status)
		require.Nil(t, got.Phone, "PUT replaces: a phone left out is cleared")
		require.Contains(t, string(body), `"endedOn":"2026-10-31"`)

		resp, body = admin.do(http.MethodPut, employeePath, map[string]any{"name": "Mas Dimas", "endedOn": "2026-09-30"})
		requireError(t, resp, body, http.StatusBadRequest, "invalid_input", "endedOn")
		resp, body = admin.do(http.MethodPut, employeePath, map[string]any{"name": "Mas Dimas", "startedOn": "2026-09-01"})
		requireError(t, resp, body, http.StatusBadRequest, "invalid_json", "")
		resp, body = admin.do(http.MethodPut, orgPath+"/employees/"+uuid.NewString(), map[string]any{"name": "Siapa"})
		requireError(t, resp, body, http.StatusNotFound, "employee_not_found", "")
		resp, body = supervisor.do(http.MethodPut, employeePath, map[string]any{"name": "Mas Dimas"})
		requireError(t, resp, body, http.StatusForbidden, "forbidden", "")

		resp, body = admin.do(http.MethodPut, employeePath, map[string]any{
			"name": "Mas Dimas", "membershipId": karyawanMember, "commissionEligible": true, "endedOn": nil,
		})
		require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
		require.Equal(t, apigen.EmployeeStatus("active"), decode[apigen.Employee](t, body).Status)
	})

	t.Run("setEmployeePay and listEmployeePay", func(t *testing.T) {
		payPath := employeePath + "/pay"
		resp, body := admin.do(http.MethodPost, payPath, map[string]any{"basePay": 1_750_000, "effectiveFrom": "2026-12-01"})
		require.Equal(t, http.StatusCreated, resp.StatusCode, string(body))
		pay := decode[apigen.EmployeePay](t, body)
		require.Equal(t, int64(1_750_000), pay.BasePay)
		require.Equal(t, o.Admin.Name, *pay.RecordedByName)
		require.Contains(t, string(body), `"effectiveFrom":"2026-12-01"`)

		tests := []struct {
			name   string
			body   any
			status int
			code   string
			field  string
		}{
			{"before the start", map[string]any{"basePay": 1, "effectiveFrom": "2026-09-30"}, http.StatusBadRequest, "employee_pay_before_start", "effectiveFrom"},
			{"no base pay", map[string]any{"effectiveFrom": "2026-12-01"}, http.StatusBadRequest, "invalid_input", "basePay"},
			{"a negative base pay", map[string]any{"basePay": -1, "effectiveFrom": "2026-12-01"}, http.StatusBadRequest, "invalid_input", "basePay"},
			{"no date", map[string]any{"basePay": 1}, http.StatusBadRequest, "invalid_input", "effectiveFrom"},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				resp, body := admin.do(http.MethodPost, payPath, tc.body)
				requireError(t, resp, body, tc.status, tc.code, tc.field)
			})
		}

		resp, body = admin.do(http.MethodPut, employeePath, map[string]any{
			"name": "Mas Dimas", "membershipId": karyawanMember, "endedOn": "2026-12-31",
		})
		require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
		resp, body = admin.do(http.MethodPost, payPath, map[string]any{"basePay": 1, "effectiveFrom": "2027-01-01"})
		requireError(t, resp, body, http.StatusBadRequest, "employee_pay_after_end", "effectiveFrom")
		resp, body = supervisor.do(http.MethodPost, payPath, map[string]any{"basePay": 1, "effectiveFrom": "2026-12-01"})
		requireError(t, resp, body, http.StatusForbidden, "forbidden", "")
		resp, body = admin.do(http.MethodPost, orgPath+"/employees/"+uuid.NewString()+"/pay", map[string]any{"basePay": 1, "effectiveFrom": "2026-12-01"})
		requireError(t, resp, body, http.StatusNotFound, "employee_not_found", "")

		resp, body = supervisor.do(http.MethodGet, payPath, nil)
		require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
		history := decode[apigen.EmployeePayHistory](t, body)
		require.Len(t, history, 2)
		require.Equal(t, int64(1_750_000), history[0].BasePay)
		require.Equal(t, int64(1_500_000), history[1].BasePay)
		resp, body = karyawan.do(http.MethodGet, payPath, nil)
		requireError(t, resp, body, http.StatusForbidden, "forbidden", "")
		resp, body = admin.do(http.MethodGet, orgPath+"/employees/"+uuid.NewString()+"/pay", nil)
		requireError(t, resp, body, http.StatusNotFound, "employee_not_found", "")
	})
}
