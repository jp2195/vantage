package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
)

// A query that reached a limit and one that never started are the caller's to
// act on, so neither is a 500.
func TestLimitsHaveTheirOwnAnswers(t *testing.T) {
	s := &Server{logger: slog.New(slog.DiscardHandler)}
	slow := func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
		s.fail(w, r, fmt.Errorf("query peers: %w", r.Context().Err()))
	}
	answer := func(err error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { s.fail(w, r, fmt.Errorf("query peers: %w", err)) }
	}
	for name, tc := range map[string]struct {
		h      http.HandlerFunc
		status int
		code   string
	}{
		"query_timeout":              {slow, 422, ErrTooExpensive},
		"ClickHouse's time limit":    {answer(&clickhouse.Exception{Code: 159}), 422, ErrTooExpensive},
		"ClickHouse's memory limit":  {answer(&clickhouse.Exception{Code: 241}), 422, ErrTooExpensive},
		"no free connection":         {answer(clickhouse.ErrAcquireConnTimeout), 503, ErrBusy},
		"too many on the server":     {answer(&clickhouse.Exception{Code: 202}), 503, ErrBusy},
		"any other ClickHouse error": {answer(&clickhouse.Exception{Code: 60}), 500, ErrInternal},
		"a caller that hung up":      {answer(context.Canceled), 500, ErrInternal},
		"any other error":            {answer(errors.New("x")), 500, ErrInternal},
	} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			limitTime(20*time.Millisecond, tc.h).ServeHTTP(rec, httptest.NewRequest("GET", "/v1/peers", nil))
			var body ErrorResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if rec.Code != tc.status || body.Error.Code != tc.code {
				t.Errorf("answered %d %s, want %d %s", rec.Code, body.Error.Code, tc.status, tc.code)
			}
			if (rec.Header().Get("Retry-After") != "") != (tc.status == 503) {
				t.Errorf("Retry-After is %q", rec.Header().Get("Retry-After"))
			}
		})
	}
}
