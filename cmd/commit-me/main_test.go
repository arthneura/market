package main

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func serverReplying(calls *int32, answer func(n int32) (int, string)) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(calls, 1)
		code, body := answer(n)
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}))
}

func TestPostCommitmentRetriesWhileTheIndexerCatchesUp(t *testing.T) {
	var calls int32
	srv := serverReplying(&calls, func(n int32) (int, string) {
		if n < 3 {
			return http.StatusConflict, `{"error":"not indexed yet","retry":true}`
		}
		return http.StatusOK, `{"id":1}`
	})
	defer srv.Close()

	retries := 0
	status, _, err := postCommitment(srv.Client(), srv.URL, []byte(`{}`), 10, time.Millisecond, func(int) { retries++ })
	if err != nil {
		t.Fatal(err)
	}
	if status != http.StatusOK || calls != 3 || retries != 2 {
		t.Fatalf("status %d after %d calls and %d retries", status, calls, retries)
	}
}

func TestPostCommitmentDoesNotRetryAnOrdinaryConflict(t *testing.T) {
	var calls int32
	srv := serverReplying(&calls, func(int32) (int, string) {
		return http.StatusConflict, `{"error":"this offer is already linked to a different commitment"}`
	})
	defer srv.Close()

	status, _, err := postCommitment(srv.Client(), srv.URL, []byte(`{}`), 10, time.Millisecond, nil)
	if err != nil {
		t.Fatal(err)
	}
	if status != http.StatusConflict || calls != 1 {
		t.Fatalf("status %d after %d calls; a conflict without retry:true must stop at once", status, calls)
	}
}

func TestPostCommitmentGivesUpAfterTheLastAttempt(t *testing.T) {
	var calls int32
	srv := serverReplying(&calls, func(int32) (int, string) {
		return http.StatusConflict, `{"retry":true}`
	})
	defer srv.Close()

	status, _, err := postCommitment(srv.Client(), srv.URL, []byte(`{}`), 4, time.Millisecond, nil)
	if err != nil {
		t.Fatal(err)
	}
	if status != http.StatusConflict || calls != 4 {
		t.Fatalf("status %d after %d calls, want 409 after exactly 4", status, calls)
	}
}

func TestPostCommitmentDoesNotRetryServerErrors(t *testing.T) {
	var calls int32
	srv := serverReplying(&calls, func(int32) (int, string) {
		return http.StatusInternalServerError, `{"error":"boom"}`
	})
	defer srv.Close()

	status, _, err := postCommitment(srv.Client(), srv.URL, []byte(`{}`), 10, time.Millisecond, nil)
	if err != nil {
		t.Fatal(err)
	}
	if status != http.StatusInternalServerError || calls != 1 {
		t.Fatalf("status %d after %d calls", status, calls)
	}
}
