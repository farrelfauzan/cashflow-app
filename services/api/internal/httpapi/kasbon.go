package httpapi

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/farrelfauzan/cashflow-app/services/api/internal/httpapi/apigen"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/payroll"
)

func (s *Server) listKasbon(w http.ResponseWriter, r *http.Request) {
	p, ok := principalFrom(r.Context())
	if !ok {
		s.fail(w, r, errMissingContext)
		return
	}
	id, ok := s.employeeID(w, r)
	if !ok {
		return
	}
	rows, err := s.Payroll.ListKasbon(r.Context(), p, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make(apigen.KasbonList, len(rows))
	for i, k := range rows {
		out[i] = toAPIKasbon(k)
	}
	s.writeJSON(w, http.StatusOK, out)
}

func (s *Server) createKasbon(w http.ResponseWriter, r *http.Request) {
	p, ok := principalFrom(r.Context())
	if !ok {
		s.fail(w, r, errMissingContext)
		return
	}
	id, ok := s.employeeID(w, r)
	if !ok {
		return
	}
	var body apigen.KasbonInput
	if !s.decode(w, r, &body) {
		return
	}
	in := payroll.KasbonInput{
		Amount: body.Amount, Installment: body.Installment, GivenOn: body.GivenOn.Time,
		Method: string(body.Method), RequestID: body.RequestId,
	}
	if body.Note != nil {
		in.Note = *body.Note
	}
	k, created, err := s.Payroll.CreateKasbon(r.Context(), p, id, in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeJSON(w, createdStatus(created), toAPIKasbon(k))
}

func (s *Server) recordKasbonRepayment(w http.ResponseWriter, r *http.Request) {
	p, ok := principalFrom(r.Context())
	if !ok {
		s.fail(w, r, errMissingContext)
		return
	}
	id, ok := s.employeeID(w, r)
	if !ok {
		return
	}
	kasbonID, err := uuid.Parse(chi.URLParam(r, "kasbonID"))
	if err != nil {
		s.writeError(w, http.StatusNotFound, "kasbon_not_found", kasbonNotFoundMessage)
		return
	}
	var body apigen.KasbonRepaymentInput
	if !s.decode(w, r, &body) {
		return
	}
	in := payroll.RepaymentInput{Amount: body.Amount, ReceivedOn: body.ReceivedOn.Time, RequestID: body.RequestId}
	if body.Note != nil {
		in.Note = *body.Note
	}
	k, created, err := s.Payroll.RecordKasbonRepayment(r.Context(), p, id, kasbonID, in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeJSON(w, createdStatus(created), toAPIKasbon(k))
}

func (s *Server) listPayrollAdjustments(w http.ResponseWriter, r *http.Request) {
	p, ok := principalFrom(r.Context())
	if !ok {
		s.fail(w, r, errMissingContext)
		return
	}
	id, ok := s.employeeID(w, r)
	if !ok {
		return
	}
	month, ok := parseMonth(r.URL.Query().Get("month"))
	if !ok {
		s.writeErrorField(w, http.StatusBadRequest, "invalid_input", monthMessage, "month")
		return
	}
	rows, err := s.Payroll.ListAdjustments(r.Context(), p, id, month)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make(apigen.PayrollAdjustmentList, len(rows))
	for i, a := range rows {
		out[i] = toAPIAdjustment(a)
	}
	s.writeJSON(w, http.StatusOK, out)
}

func (s *Server) createPayrollAdjustment(w http.ResponseWriter, r *http.Request) {
	p, ok := principalFrom(r.Context())
	if !ok {
		s.fail(w, r, errMissingContext)
		return
	}
	id, ok := s.employeeID(w, r)
	if !ok {
		return
	}
	var body apigen.PayrollAdjustmentInput
	if !s.decode(w, r, &body) {
		return
	}
	month, ok := parseMonth(body.Month)
	if !ok {
		s.writeErrorField(w, http.StatusBadRequest, "invalid_input", monthMessage, "month")
		return
	}
	a, created, err := s.Payroll.CreateAdjustment(r.Context(), p, id, payroll.AdjustmentInput{
		Month: month, Kind: string(body.Kind), Amount: body.Amount, Note: body.Note, RequestID: body.RequestId,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeJSON(w, createdStatus(created), toAPIAdjustment(a))
}

func (s *Server) voidPayrollAdjustment(w http.ResponseWriter, r *http.Request) {
	p, ok := principalFrom(r.Context())
	if !ok {
		s.fail(w, r, errMissingContext)
		return
	}
	id, ok := s.employeeID(w, r)
	if !ok {
		return
	}
	adjustmentID, err := uuid.Parse(chi.URLParam(r, "adjustmentID"))
	if err != nil {
		s.writeError(w, http.StatusNotFound, "payroll_adjustment_not_found", adjustmentNotFoundMessage)
		return
	}
	var body apigen.PayrollAdjustmentVoidInput
	if !s.decode(w, r, &body) {
		return
	}
	a, err := s.Payroll.VoidAdjustment(r.Context(), p, id, adjustmentID, body.Reason)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, toAPIAdjustment(a))
}

const (
	kasbonNotFoundMessage     = "Kasbon tidak ditemukan."
	adjustmentNotFoundMessage = "Lembur, bonus atau potongan ini tidak ditemukan."
)

// failKasbon answers the payroll package's kasbon and adjustment errors; it returns false for any
// other error.
func (s *Server) failKasbon(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, payroll.ErrKasbonNotFound):
		s.writeError(w, http.StatusNotFound, "kasbon_not_found", kasbonNotFoundMessage)
	case errors.Is(err, payroll.ErrRepaymentAboveOutstanding):
		s.writeErrorField(w, http.StatusConflict, "kasbon_repayment_above_outstanding",
			"Jumlah pelunasan lebih dari sisa kasbon. Muat ulang halaman untuk melihat sisanya.", "amount")
	case errors.Is(err, payroll.ErrAdjustmentNotFound):
		s.writeError(w, http.StatusNotFound, "payroll_adjustment_not_found", adjustmentNotFoundMessage)
	case errors.Is(err, payroll.ErrAdjustmentVoided):
		s.writeError(w, http.StatusConflict, "payroll_adjustment_voided", "Data ini sudah dibatalkan.")
	case errors.Is(err, payroll.ErrRequestIDReused):
		s.writeErrorField(w, http.StatusConflict, "request_id_reused",
			"Permintaan ini sudah dipakai untuk data lain. Muat ulang halaman lalu coba lagi.", "requestId")
	default:
		return false
	}
	return true
}

func toAPIKasbon(k payroll.Kasbon) apigen.Kasbon {
	out := apigen.Kasbon{
		Id: k.ID, Amount: k.Amount, Installment: k.Installment, GivenOn: openapi_types.Date{Time: k.GivenOn},
		Method: apigen.KasbonMethod(k.Method), Note: k.Note, Repaid: k.Repaid, Outstanding: k.Outstanding,
		NextDeduction: k.NextDeduction,
		Status:        apigen.KasbonStatus(k.Status), RecordedAt: k.RecordedAt, RecordedByName: k.RecordedByName,
		Repayments: make([]apigen.KasbonRepayment, len(k.Repayments)),
	}
	for i, r := range k.Repayments {
		out.Repayments[i] = apigen.KasbonRepayment{
			Id: r.ID, Amount: r.Amount, Kind: apigen.KasbonRepaymentKind(r.Kind), PayslipId: r.PayslipID,
			ReceivedOn: openapi_types.Date{Time: r.ReceivedOn}, Note: r.Note,
			RecordedAt: r.RecordedAt, RecordedByName: r.RecordedByName,
		}
	}
	return out
}

func toAPIAdjustment(a payroll.Adjustment) apigen.PayrollAdjustment {
	out := apigen.PayrollAdjustment{
		Id: a.ID, Month: a.Month.Format("2006-01"), Kind: apigen.PayrollAdjustmentKind(a.Kind), Amount: a.Amount,
		Note: a.Note, RecordedAt: a.RecordedAt, RecordedByName: a.RecordedByName,
		AllowedActions: make([]apigen.PayrollAdjustmentAllowedActions, len(a.AllowedActions)),
	}
	for i, action := range a.AllowedActions {
		out.AllowedActions[i] = apigen.PayrollAdjustmentAllowedActions(action)
	}
	if a.Void != nil {
		out.Void = &apigen.PayrollAdjustmentVoid{Reason: a.Void.Reason, VoidedAt: a.Void.VoidedAt, VoidedByName: a.Void.VoidedByName}
	}
	return out
}
