package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
)

// errQueryTimeout is the cause a request's context is canceled with when
// query_timeout runs out.
var errQueryTimeout = errors.New("query_timeout reached")

// limitTime cancels a request's queries after d.
//
// It is not a context deadline: clickhouse-go turns one into a
// max_execution_time setting on every statement, which ClickHouse refuses from
// a user with readonly = 1.
func limitTime(d time.Duration, next http.Handler) http.Handler {
	if d <= 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithCancelCause(r.Context())
		defer cancel(nil)
		t := time.AfterFunc(d, func() { cancel(errQueryTimeout) })
		defer t.Stop()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// The ClickHouse error codes for a statement that reached a limit, and for a
// server that is running too many.
const (
	chTimeoutExceeded     = 159
	chTooSlow             = 160
	chTooManyQueries      = 202
	chMemoryLimitExceeded = 241
)

// limitReached names the limit on what one query may cost that r's query
// reached, this daemon's or the ClickHouse user's, or is "" if err is
// something else.
func limitReached(r *http.Request, err error) string {
	if errors.Is(context.Cause(r.Context()), errQueryTimeout) {
		return "query_timeout"
	}
	var ex *clickhouse.Exception
	if !errors.As(err, &ex) {
		return ""
	}
	switch ex.Code {
	case chTimeoutExceeded, chTooSlow:
		return "ClickHouse time limit"
	case chMemoryLimitExceeded:
		return "ClickHouse memory limit"
	}
	return ""
}

// busy reports whether err is a query that never started because too many
// others were running.
func busy(err error) bool {
	var ex *clickhouse.Exception
	return errors.Is(err, clickhouse.ErrAcquireConnTimeout) ||
		errors.As(err, &ex) && ex.Code == chTooManyQueries
}
