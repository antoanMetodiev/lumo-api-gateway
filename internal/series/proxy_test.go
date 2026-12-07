package series

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"lumo-api-gateway/internal/downstream"
)

// An unreachable series-svc (restarting, down) must be a 502 so my-app's
// gatewayFetch retries the read on the Render backup; an answer from the
// service is passed on as it is.
func TestProxyOr500(t *testing.T) {
	cases := []struct {
		name string
		res  *downstream.Result
		err  error
		want int
	}{
		{"unreachable", nil, errors.New("dial tcp: connection refused"), http.StatusBadGateway},
		{"ok", &downstream.Result{StatusCode: http.StatusOK, Body: []byte(`[]`)}, nil, http.StatusOK},
		{"bad request passes through", &downstream.Result{StatusCode: http.StatusBadRequest, Body: []byte(`invalid currentCinemaRecordId`)}, nil, http.StatusBadRequest},
		{"not found passes through", &downstream.Result{StatusCode: http.StatusNotFound}, nil, http.StatusNotFound},
		{"service error", &downstream.Result{StatusCode: http.StatusInternalServerError, Body: []byte(`oops`)}, nil, http.StatusInternalServerError},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		proxyOr500(rec, "GET /x", c.res, c.err)
		if rec.Code != c.want {
			t.Errorf("%s: status = %d, want %d", c.name, rec.Code, c.want)
		}
	}
}
