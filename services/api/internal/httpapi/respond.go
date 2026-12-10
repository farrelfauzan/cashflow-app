package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/farrelfauzan/cashflow-app/services/api/internal/auth"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/authz"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/billing"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/httpapi/apigen"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/member"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/messaging"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/paylink"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/property"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/qris"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/tenant"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/tenantimport"
)

// fail turns a domain error into a response. Messages are in Bahasa Indonesia and never carry
// internal detail; anything unexpected is logged and answered with a generic 500.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var input *member.InputError
	var propertyInput *property.InputError
	var tenantInput *tenant.InputError
	var fileErr *tenantimport.FileError
	var termErr *tenant.TermError
	var invoiced *tenant.InvoicedError
	var invoicedPrice *property.InvoicedPriceError
	var billingInput *billing.InputError
	var billingMissing *billing.NotFoundError
	if s.failPromise(w, err) || s.failUpload(w, err) || s.failDeposit(w, err) || s.failVisit(w, err) || s.failPayroll(w, err) ||
		s.failKasbon(w, err) {
		return
	}
	switch {
	case errors.As(err, &input):
		s.writeErrorField(w, http.StatusBadRequest, "invalid_input", input.Message, input.Field)
	case errors.As(err, &propertyInput):
		s.writeErrorField(w, http.StatusBadRequest, "invalid_input", propertyInput.Message, propertyInput.Field)
	case errors.As(err, &tenantInput):
		s.writeErrorField(w, http.StatusBadRequest, "invalid_input", tenantInput.Message, tenantInput.Field)
	case errors.As(err, &billingInput):
		s.writeErrorField(w, http.StatusBadRequest, "invalid_input", billingInput.Message, billingInput.Field)
	case errors.As(err, &billingMissing):
		s.writeErrorField(w, http.StatusNotFound, "not_found", "Tidak ditemukan.", billingMissing.Field)
	case errors.Is(err, billing.ErrRequestIDReused):
		s.writeErrorField(w, http.StatusConflict, "request_id_reused",
			"Permintaan ini sudah dipakai untuk data lain. Muat ulang halaman lalu coba lagi.", "requestId")
	case errors.Is(err, billing.ErrReceiptPhotoAttached):
		s.writeError(w, http.StatusConflict, "receipt_photo_attached", "Pembayaran ini sudah punya foto.")
	case errors.Is(err, billing.ErrReceiptPhotoInvalid):
		s.writeErrorField(w, http.StatusBadRequest, "receipt_photo_upload_invalid",
			"Foto ini tidak bisa dipakai untuk pembayaran ini. Ambil foto lagi.", billingErrorField(err, "uploadId"))
	case errors.Is(err, billing.ErrReceiptPhotoRefused):
		s.writeErrorField(w, http.StatusConflict, "receipt_photo_upload_refused",
			"Foto ini ditolak saat diperiksa. Ambil foto lagi.", billingErrorField(err, "uploadId"))
	case errors.Is(err, billing.ErrCorrectionNoChange):
		s.writeErrorField(w, http.StatusConflict, "correction_no_change",
			"Nominal baru sama dengan nominal sekarang. Tidak ada yang dikoreksi.", "newAmount")
	case errors.Is(err, billing.ErrCorrectionBelowZero):
		s.writeErrorField(w, http.StatusConflict, "correction_below_zero",
			"Koreksi ini membuat nominal di bawah nol.", "amountDelta")
	case errors.Is(err, billing.ErrMeteredChargeBilled):
		s.writeError(w, http.StatusConflict, "metered_charge_billed",
			"Jumlah bulan ini sudah ditagihkan, jadi tidak bisa diubah lagi. Perbaiki dengan koreksi nominal pada tagihannya.")
	case errors.Is(err, paylink.ErrLinkNotFound):
		s.writeError(w, http.StatusNotFound, "payment_link_not_found", "Link pembayaran tidak ditemukan atau sudah tidak berlaku.")
	case errors.Is(err, paylink.ErrLinkExpired):
		s.writeError(w, http.StatusGone, "payment_link_expired", "Link pembayaran ini sudah kedaluwarsa. Minta link baru ke pengelola.")
	case errors.Is(err, billing.ErrPreviewAmountInvalid):
		s.writeErrorField(w, http.StatusBadRequest, "invalid_input", previewAmountMessage, "amount")
	case errors.Is(err, billing.ErrAmountAboveOutstanding):
		s.writeErrorField(w, http.StatusBadRequest, "amount_above_outstanding", "Nominal melebihi sisa tagihan.", "amount")
	case errors.Is(err, qris.ErrNoAttempt):
		s.writeError(w, http.StatusNotFound, "qris_not_found", "Belum ada QR untuk tagihan ini.")
	case errors.Is(err, qris.ErrQRGone):
		s.writeError(w, http.StatusGone, "qris_expired", "QR sudah tidak berlaku. Buat QR baru.")
	case errors.Is(err, qris.ErrInvalidAmount):
		s.writeErrorField(w, http.StatusBadRequest, "invalid_input", "Jumlah harus lebih dari Rp0.", "amount")
	case errors.Is(err, qris.ErrAmountAboveLimit):
		s.writeErrorField(w, http.StatusBadRequest, "qris_amount_above_limit",
			"QRIS paling banyak Rp10.000.000 sekali bayar. Bayar sisanya dengan QR berikutnya atau transfer bank.", "amount")
	case errors.Is(err, qris.ErrAmountAboveOutstanding):
		s.writeErrorField(w, http.StatusBadRequest, "qris_amount_above_outstanding", "Jumlah melebihi sisa tagihan.", "amount")
	case errors.Is(err, qris.ErrNothingToPay):
		s.writeError(w, http.StatusConflict, "nothing_to_pay", "Tidak ada tagihan yang perlu dibayar.")
	case errors.Is(err, qris.ErrBusy):
		s.writeError(w, http.StatusConflict, "qris_busy", "QR sedang diproses. Tunggu sebentar.")
	case errors.Is(err, qris.ErrGenerateLimit):
		s.writeError(w, http.StatusTooManyRequests, "qris_limit",
			"Batas pembuatan QR hari ini sudah tercapai. Bayar lewat transfer bank atau coba lagi besok.")
	case errors.Is(err, qris.ErrOverloaded):
		// Nothing reached AutoGoPay: trying again in a moment is safe.
		w.Header().Set("Retry-After", "5")
		s.writeError(w, http.StatusServiceUnavailable, "qris_overloaded", "Banyak yang sedang membayar. Coba lagi sebentar.")
	case errors.Is(err, qris.ErrUnavailable):
		s.writeError(w, http.StatusServiceUnavailable, "qris_unavailable",
			"QRIS sedang gangguan. Silakan bayar lewat transfer bank.")
	case errors.Is(err, paylink.ErrInvoicePastWindow):
		s.writeError(w, http.StatusConflict, "payment_link_expired_invoice",
			"Tagihan ini sudah lunas atau dibatalkan lebih dari 30 hari yang lalu, jadi link pembayaran baru tidak bisa dibuat.")
	case errors.As(err, &fileErr):
		s.writeErrorField(w, http.StatusBadRequest, "invalid_input", fileErr.Message, "file")
	case errors.Is(err, auth.ErrInvalidPhone):
		s.writeErrorField(w, http.StatusBadRequest, "invalid_phone", "Nomor WhatsApp tidak valid.", "phone")
	case errors.Is(err, auth.ErrInvalidCode):
		s.writeErrorField(w, http.StatusBadRequest, "invalid_code", "Kode salah atau sudah kedaluwarsa.", "code")
	case errors.Is(err, auth.ErrRateLimited):
		s.writeError(w, http.StatusTooManyRequests, "rate_limited", "Terlalu banyak percobaan. Coba lagi dalam 15 menit.")
	case errors.Is(err, auth.ErrUnauthenticated):
		s.writeError(w, http.StatusUnauthorized, "unauthenticated", "Silakan masuk terlebih dahulu.")
	case errors.Is(err, authz.ErrForbidden):
		s.log.InfoContext(r.Context(), "permission denied", "error", err)
		s.writeError(w, http.StatusForbidden, "forbidden", "Anda tidak punya akses untuk tindakan ini.")
	case errors.Is(err, authz.ErrNotMember), errors.Is(err, member.ErrNotFound), errors.Is(err, property.ErrNotFound),
		errors.Is(err, tenant.ErrNotFound), errors.Is(err, paylink.ErrInvoiceNotFound):
		s.notFound(w, r)
	case errors.Is(err, property.ErrNameTaken):
		s.writeErrorField(w, http.StatusConflict, "name_taken", "Nama properti ini sudah dipakai.", "name")
	case errors.Is(err, property.ErrLabelTaken):
		s.writeErrorField(w, http.StatusConflict, "label_taken", "Nama unit ini sudah dipakai di properti ini.", "label")
	case errors.Is(err, tenant.ErrPhoneTaken):
		s.writeErrorField(w, http.StatusConflict, "phone_taken", "Nomor ini sudah dipakai penyewa lain.", "phone")
	case errors.Is(err, tenant.ErrChargeTypeTaken):
		s.writeErrorField(w, http.StatusConflict, "charge_type_taken", "Nama biaya ini sudah dipakai.", "name")
	case errors.As(err, &termErr) && errors.Is(err, tenant.ErrTermNotOffered):
		s.writeErrorField(w, http.StatusConflict, "term_not_offered",
			fmt.Sprintf("Unit ini tidak menawarkan jangka sewa %d bulan.", termErr.Months), termErr.Field)
	case errors.As(err, &termErr) && errors.Is(err, tenant.ErrNoPrice):
		s.writeErrorField(w, http.StatusConflict, "no_price",
			fmt.Sprintf("Harga sewa %d bulan untuk unit ini belum diisi.", termErr.Months), termErr.Field)
	case errors.As(err, &invoicedPrice):
		s.writeErrorField(w, http.StatusConflict, "price_too_early", fmt.Sprintf(
			"Unit ini sudah ditagih pada %s, jadi harga baru paling cepat berlaku %s.",
			invoicedPrice.InvoicedOn.Format("02/01/2006"), invoicedPrice.InvoicedOn.AddDate(0, 0, 1).Format("02/01/2006")),
			invoicedPrice.Field)
	case errors.Is(err, property.ErrPriceTooEarly):
		s.writeErrorField(w, http.StatusConflict, "price_too_early", "Harga baru paling cepat berlaku hari ini.", "effectiveFrom")
	case errors.Is(err, tenant.ErrUnitOccupied):
		s.writeErrorField(w, http.StatusConflict, "unit_occupied", "Unit ini masih disewa. Akhiri sewa yang lama dulu.", "unitId")
	case errors.As(err, &invoiced) && invoiced.Field == "billedFrom":
		s.writeErrorField(w, http.StatusConflict, "lease_has_invoices",
			"Sewa ini sudah punya tagihan, jadi mulai tagih tidak bisa diubah lagi.", invoiced.Field)
	case errors.As(err, &invoiced):
		s.writeErrorField(w, http.StatusConflict, "lease_has_invoices",
			"Sewa ini sudah punya tagihan, jadi tanggal mulai tidak bisa diubah lagi. Akhiri sewa ini dan buat sewa baru dengan tanggal yang benar.",
			invoiced.Field)
	case errors.Is(err, tenant.ErrLeaseEnded):
		s.writeError(w, http.StatusConflict, "lease_ended", "Sewa ini sudah berakhir dan tidak bisa diubah.")
	case errors.Is(err, member.ErrLastAdmin):
		s.writeError(w, http.StatusConflict, "last_admin", "Anggota ini admin terakhir yang aktif. Tambahkan admin lain dulu.")
	case errors.Is(err, member.ErrMemberDisabled):
		s.writeError(w, http.StatusConflict, "member_disabled", "Anggota ini sedang nonaktif.")
	case errors.Is(err, member.ErrNotInvited):
		s.writeError(w, http.StatusConflict, "not_invited", "Anggota ini tidak punya undangan.")
	case errors.Is(err, member.ErrInviteRateLimited):
		s.writeError(w, http.StatusTooManyRequests, "rate_limited", "Terlalu sering. Coba lagi nanti.")
	case errors.Is(err, member.ErrSendFailed):
		// The member package has logged the send; an operator only needs to act on some causes.
		if member.NeedsOperator(err) {
			s.log.ErrorContext(r.Context(), "member invitation not sent", "path", r.URL.Path)
		}
		if errors.Is(err, messaging.ErrUndeliverable) {
			// Retrying never helps and spends one of the number's daily sends.
			s.writeErrorField(w, http.StatusUnprocessableEntity, "whatsapp_undeliverable",
				"Nomor ini tidak bisa menerima WhatsApp.", "phone")
			return
		}
		s.writeError(w, http.StatusServiceUnavailable, "whatsapp_unavailable", "WhatsApp gagal mengirim. Coba lagi.")
	case errors.Is(err, member.ErrAlreadyMember):
		s.writeErrorField(w, http.StatusConflict, "already_member", "Nomor ini sudah terdaftar di usaha ini.", "phone")
	case errors.Is(err, messaging.ErrNotConnected), errors.Is(err, messaging.ErrRateLimited),
		errors.Is(err, messaging.ErrUndeliverable):
		// The platform number is logged out, throttled by WhatsApp, or cannot reach this number.
		// An operator may need to act, so log it loudly.
		s.log.ErrorContext(r.Context(), "whatsapp unavailable", "error", err)
		s.writeError(w, http.StatusServiceUnavailable, "whatsapp_unavailable",
			"WhatsApp sedang tidak bisa mengirim pesan. Coba lagi beberapa menit lagi.")
	default:
		s.log.ErrorContext(r.Context(), "request failed", "error", err)
		s.writeError(w, http.StatusInternalServerError, "internal", "Terjadi kesalahan. Coba lagi.")
	}
}

// decode reads a single JSON object into dst and rejects unknown fields. It answers the request
// itself and returns false when the body is not acceptable.
func (s *Server) decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	return s.decodeFrom(w, r.Body, dst)
}

// decodeKeys is decode that also returns the top-level keys the body named, so a handler can
// tell a key sent as null from a key left out.
func (s *Server) decodeKeys(w http.ResponseWriter, r *http.Request, dst any) (map[string]json.RawMessage, bool) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			s.writeError(w, http.StatusRequestEntityTooLarge, "too_large", "Permintaan terlalu besar.")
			return nil, false
		}
		s.writeError(w, http.StatusBadRequest, "invalid_json", "Format permintaan tidak valid.")
		return nil, false
	}
	if !s.decodeFrom(w, bytes.NewReader(body), dst) {
		return nil, false
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(body, &keys); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "Format permintaan tidak valid.")
		return nil, false
	}
	return keys, true
}

func (s *Server) decodeFrom(w http.ResponseWriter, body io.Reader, dst any) bool {
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil || dec.More() {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			s.writeError(w, http.StatusRequestEntityTooLarge, "too_large", "Permintaan terlalu besar.")
			return false
		}
		s.writeError(w, http.StatusBadRequest, "invalid_json", "Format permintaan tidak valid.")
		return false
	}
	return true
}

func (s *Server) writeError(w http.ResponseWriter, status int, code, message string) {
	s.writeErrorField(w, status, code, message, "")
}

func (s *Server) writeErrorField(w http.ResponseWriter, status int, code, message, field string) {
	var body apigen.Error
	body.Error.Code = code
	body.Error.Message = message
	if field != "" {
		body.Error.Field = &field
	}
	s.writeJSON(w, status, body)
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		s.log.Error("writing response", "error", err)
	}
}

// billingErrorField returns the input field a billing error names (a *billing.FieldError), or def.
func billingErrorField(err error, def string) string {
	var fe *billing.FieldError
	if errors.As(err, &fe) {
		return fe.Field
	}
	return def
}
