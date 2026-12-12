package handlers

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/logger"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// firstActivityStore233 stubs the listen store used by the first-activity handler.
type firstActivityStore233 struct {
	db.ListenStore
	unix int64
	err  error
}

func (s firstActivityStore233) GetFirstListenUnix(context.Context) (int64, error) {
	return s.unix, s.err
}

// firstActivityCall233 runs the production handler with a captured logger.
func firstActivityCall233(t *testing.T, store db.ListenStore, log *bytes.Buffer) *httptest.ResponseRecorder {
	t.Helper()
	l := zerolog.New(log).Level(zerolog.DebugLevel)
	req := httptest.NewRequest(http.MethodGet, "/apis/tunetrail/v1/profiles/test/first-activity", nil)
	req = req.WithContext(logger.NewContext(&l))
	w := httptest.NewRecorder()
	FirstActivityHandler(store)(w, req)
	return w
}

// TestFirstActivityEmptyHistory233 answers 200 with a null time when the store
// reports an empty history, without logging an error.
func TestFirstActivityEmptyHistory233(t *testing.T) {
	var log bytes.Buffer
	w := firstActivityCall233(t, firstActivityStore233{err: db.ErrNotFound}, &log)
	require.Equal(t, 200, w.Code)
	require.JSONEq(t, `{"time":null}`, w.Body.String())
	require.NotContains(t, log.String(), `"level":"error"`)
}

// TestFirstActivityWithHistory233 keeps the original response shape for a real first listen.
func TestFirstActivityWithHistory233(t *testing.T) {
	var log bytes.Buffer
	ts := time.Date(2024, time.May, 6, 7, 8, 9, 0, time.UTC).Unix()
	w := firstActivityCall233(t, firstActivityStore233{unix: ts}, &log)
	require.Equal(t, 200, w.Code)
	require.JSONEq(t, `{"time":"2024-05-06T07:08:09Z"}`, w.Body.String())
}

// TestFirstActivityStoreFailure233 keeps real store failures at 500, logs them
// at error level and hides details from the client.
func TestFirstActivityStoreFailure233(t *testing.T) {
	var log bytes.Buffer
	w := firstActivityCall233(t, firstActivityStore233{err: errors.New("fictional-boom-233")}, &log)
	require.Equal(t, 500, w.Code)
	require.JSONEq(t, `{"error":"failed to get first listen activity"}`, w.Body.String())
	require.NotContains(t, w.Body.String(), "fictional-boom-233")
	require.Contains(t, log.String(), `"level":"error"`)
	require.Contains(t, log.String(), "fictional-boom-233")
}
