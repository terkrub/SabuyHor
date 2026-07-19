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

// easySlipStub mimics EasySlip: the JSON (QR payload) call fails with
// "invalid_image" — exactly what production returned for LINE-forwarded slips —
// while the multipart (image) call succeeds.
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

// The production bug: the LINE path only tried the QR payload, so a slip that
// EasySlip could read from the IMAGE was failed outright ("invalid_image" is not
// retriable). The fallback must recover it.
func TestVerifyWithFallback_ImageRecoversRejectedPayload(t *testing.T) {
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

// A good QR must NOT trigger a needless image upload (it costs an extra call).
func TestVerifyWithFallback_UsesQRWhenItWorks(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			t.Error("image upload must not happen when the QR payload succeeds")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":200,"data":{"transRef":"QR-OK","amount":{"local":{"amount":51}}}}`))
	}))
	defer srv.Close()

	slip, err := verifierWith(srv.URL).verifyWithFallback(context.Background(), "payload", []byte("img"), "image/jpeg")
	if err != nil || slip.TransRef != "QR-OK" {
		t.Fatalf("expected QR success, got slip=%+v err=%v", slip, err)
	}
	if calls != 1 {
		t.Fatalf("expected exactly 1 EasySlip call, got %d", calls)
	}
}

// When both fail we surface the IMAGE error (the more relevant final signal).
func TestVerifyWithFallback_BothFail(t *testing.T) {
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

// THE CRITICAL INVARIANT (user: "some bank still need retry" + "image retry on
// every attempt no matter what it failed from"). The image IS attempted even
// when the QR failed with the retriable slip_not_found — but the surfaced error
// must STAY retriable, because handleVerifyError decides retry-vs-give-up purely
// on that error. If the image's non-retriable "invalid_image" leaked out here it
// would kill the 10-min retry window slow banks depend on.
func TestVerifyWithFallback_SlipNotFoundStaysRetriableEvenAfterImage(t *testing.T) {
	imageCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			imageCalls++
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"status":400,"message":"invalid_image"}`))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"status":404,"message":"slip_not_found"}`))
	}))
	defer srv.Close()

	_, err := verifierWith(srv.URL).verifyWithFallback(
		context.Background(), "payload", []byte("img"), "image/jpeg")
	if err == nil {
		t.Fatal("expected an error")
	}
	if imageCalls != 1 {
		t.Fatalf("image must be tried on every attempt, got %d image calls", imageCalls)
	}
	if !helpers.IsRetriable(err) {
		t.Fatalf("slip_not_found must stay RETRIABLE so slow banks get retried, got %v", err)
	}
}

// The image rescues a slow-bank-looking failure: EasySlip reports slip_not_found
// for OUR locally decoded payload (which was subtly wrong), but re-reads the QR
// off the image itself and finds the transfer. Before this, such a slip retried
// fruitlessly for an hour and then failed.
func TestVerifyWithFallback_ImageRescuesSlipNotFound(t *testing.T) {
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

// The REVERSE tiebreak direction: non-retriable QR + retriable image. The
// surfaced error must be the retriable one so the slip keeps retrying. Without
// this, a "simplification" of the tiebreak to `return nil, qrErr` would pass
// every other test in this file while silently killing the retry window.
func TestVerifyWithFallback_NonRetriableQRPlusRetriableImageStaysRetriable(t *testing.T) {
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

// Both retriable → still retriable (the image error is fine to surface).
func TestVerifyWithFallback_BothRetriableStaysRetriable(t *testing.T) {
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
