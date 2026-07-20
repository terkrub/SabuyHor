package controllers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sabuyhor/backend/helpers"
)

// easySlipStub mimics EasySlip's two endpoints. The JSON (QR payload) branch is
// retained deliberately: verification is image-only now, so a test that trips it
// is proving we called an endpoint we shouldn't have.
func easySlipStub(t *testing.T, payloadStatus int, payloadBody string, imageOK bool) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		isImage := strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/")
		w.Header().Set("Content-Type", "application/json")
		if !isImage {
			w.WriteHeader(payloadStatus)
			_, _ = w.Write([]byte(payloadBody))
			return
		}
		if !imageOK {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"status":400,"message":"invalid_image"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":200,"data":{"transRef":"A6499158710564764",` +
			`"amount":{"amount":51,"local":{"amount":51,"currency":"THB"}}}}`))
	}))
}

func verifierWith(url string) *SlipVerifier {
	return &SlipVerifier{EasySlip: helpers.NewEasySlipClient("test-key", url)}
}

// The original production bug in its final form: LINE recompresses forwarded
// slips so the embedded QR is unreadable, but EasySlip reads the same slip fine
// from the IMAGE. Now that the image is the ONLY call, this is simply the happy
// path — kept because it uses a realistic payload and asserts the parsed fields.
func TestVerifyWithFallback_ReadsSlipFromImage(t *testing.T) {
	srv := easySlipStub(t, http.StatusBadRequest, `{"status":400,"message":"invalid_image"}`, true)
	defer srv.Close()

	slip, err := verifierWith(srv.URL).verifyWithFallback(
		context.Background(),
		"0038000600000101030060217A64991587105647645102TH9104B52B",
		[]byte("fake-jpeg-bytes"), "image/jpeg",
	)
	if err != nil {
		t.Fatalf("image fallback should have recovered the slip, got err: %v", err)
	}
	if slip.TransRef != "A6499158710564764" {
		t.Fatalf("transRef = %q, want A6499158710564764", slip.TransRef)
	}
	if slip.Amount.Local.Amount != 51 {
		t.Fatalf("amount = %v, want 51", slip.Amount.Local.Amount)
	}
}

// EasySlip bills per call, so when an image is present it must be the ONLY
// call — the QR-payload endpoint is never touched. This is the credit-saving
// contract (owner: "keep only image verify to reduce credit use"); the previous
// QR-then-image order billed twice for every chat-compressed slip.
func TestVerifyWithFallback_ImageOnly_NeverCallsQREndpoint(t *testing.T) {
	calls, imageCalls := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			imageCalls++
		} else {
			t.Error("the QR-payload endpoint must NOT be called when an image is available — it costs a credit")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":200,"data":{"transRef":"IMG-OK","amount":{"local":{"amount":51}}}}`))
	}))
	defer srv.Close()

	slip, err := verifierWith(srv.URL).verifyWithFallback(context.Background(), "payload", []byte("img"), "image/jpeg")
	if err != nil || slip.TransRef != "IMG-OK" {
		t.Fatalf("expected the image call to carry it, got slip=%+v err=%v", slip, err)
	}
	if calls != 1 || imageCalls != 1 {
		t.Fatalf("expected exactly ONE EasySlip call and it must be the image one, got calls=%d image=%d", calls, imageCalls)
	}
}

// The image call failing is the whole story now — its error is what
// handleVerifyError classifies. (Pre-image-only this asserted a QR-vs-image
// tiebreak; with one call there is no tiebreak left to get wrong.)
func TestVerifyWithFallback_ImageErrorSurfaces(t *testing.T) {
	srv := easySlipStub(t, http.StatusBadRequest, `{"status":400,"message":"invalid_payload"}`, false)
	defer srv.Close()

	_, err := verifierWith(srv.URL).verifyWithFallback(context.Background(), "payload", []byte("img"), "image/jpeg")
	if err == nil {
		t.Fatal("expected an error when both payload and image fail")
	}
	var es *helpers.EasySlipError
	if !errors.As(err, &es) || es.Code != "invalid_image" {
		t.Fatalf("expected the image error (invalid_image) to surface, got %v", err)
	}
}

// STILL THE CRITICAL INVARIANT (user: "some bank still need retry"). With a
// single call there is no tiebreak to get wrong — the one error's retriability
// drives handleVerifyError directly — so a slow bank's slip_not_found from the
// IMAGE call must keep the 10-min retry window alive.
func TestVerifyWithFallback_SlipNotFoundFromImageStaysRetriable(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"status":404,"message":"slip_not_found"}`))
	}))
	defer srv.Close()

	_, err := verifierWith(srv.URL).verifyWithFallback(
		context.Background(), "payload", []byte("img"), "image/jpeg")
	if err == nil {
		t.Fatal("expected an error")
	}
	if calls != 1 {
		t.Fatalf("a failed attempt must still cost exactly ONE credit, got %d calls", calls)
	}
	if !helpers.IsRetriable(err) {
		t.Fatalf("slip_not_found must stay RETRIABLE so slow banks get retried, got %v", err)
	}
}

// EasySlip re-reads the QR off the image itself, which is exactly why the
// separate payload call was droppable: anything the payload could have told us,
// the image call tells us too. The stub here still answers the (now unused) QR
// endpoint with slip_not_found to prove we never consult it.
func TestVerifyWithFallback_ImageAloneFindsTheSlip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":200,"data":{"transRef":"RESCUED","amount":{"local":{"amount":51}}}}`))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"status":404,"message":"slip_not_found"}`))
	}))
	defer srv.Close()

	slip, err := verifierWith(srv.URL).verifyWithFallback(
		context.Background(), "payload", []byte("img"), "image/jpeg")
	if err != nil || slip.TransRef != "RESCUED" {
		t.Fatalf("image should have rescued the slip, got slip=%+v err=%v", slip, err)
	}
}

// A retriable IMAGE error (rate_limit) must keep the slip retriable — this is
// the guarantee slow banks depend on, and the only error source that remains.
func TestVerifyWithFallback_RetriableImageErrorStaysRetriable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"status":429,"message":"rate_limit"}`))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"status":400,"message":"invalid_payload"}`))
	}))
	defer srv.Close()

	_, err := verifierWith(srv.URL).verifyWithFallback(
		context.Background(), "payload", []byte("img"), "image/jpeg")
	if !helpers.IsRetriable(err) {
		t.Fatalf("a retriable IMAGE error must keep the slip retriable, got %v", err)
	}
	var es *helpers.EasySlipError
	if !errors.As(err, &es) || es.Code != "rate_limit" {
		t.Fatalf("expected the rate_limit image error to surface, got %v", err)
	}
}

// A retriable image error stays retriable regardless of what the (unused) QR
// endpoint would have said.
func TestVerifyWithFallback_RetriableStaysRetriable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"status":404,"message":"slip_not_found"}`))
	}))
	defer srv.Close()

	_, err := verifierWith(srv.URL).verifyWithFallback(
		context.Background(), "payload", []byte("img"), "image/jpeg")
	if !helpers.IsRetriable(err) {
		t.Fatalf("expected a retriable error, got %v", err)
	}
}

// Nothing to verify at all must be an error, never (nil, nil) — the caller
// dereferences the slip immediately.
func TestVerifyWithFallback_NoPayloadNoImageErrors(t *testing.T) {
	srv := easySlipStub(t, http.StatusOK, `{"status":200,"data":{}}`, true)
	defer srv.Close()

	slip, err := verifierWith(srv.URL).verifyWithFallback(context.Background(), "", nil, "")
	if err == nil {
		t.Fatalf("expected an error, got slip=%+v", slip)
	}
}

// No image stored (older rows) → the QR error is returned unchanged.
func TestVerifyWithFallback_NoImageKeepsQRError(t *testing.T) {
	srv := easySlipStub(t, http.StatusBadRequest, `{"status":400,"message":"invalid_payload"}`, true)
	defer srv.Close()

	_, err := verifierWith(srv.URL).verifyWithFallback(context.Background(), "payload", nil, "")
	var es *helpers.EasySlipError
	if err == nil || !errors.As(err, &es) || es.Code != "invalid_payload" {
		t.Fatalf("expected the original QR error, got %v", err)
	}
}
