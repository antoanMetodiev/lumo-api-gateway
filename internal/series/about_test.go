package series

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"lumo-api-gateway/internal/downstream"
)

// Search by description: ?about= reaches series-svc for the list and the count.
func TestDiscoverForwardsAbout(t *testing.T) {
	var got []string
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.Path+" "+r.URL.Query().Get("about"))
		w.Write([]byte(`[]`))
	}))
	defer svc.Close()
	c := NewClient(downstream.New("secret"), svc.URL)
	ctx := context.Background()
	if _, err := c.DiscoverSeries(ctx, "", "", "", "", "", "", "обир в казино", "0", "30"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.DiscoverSeriesCount(ctx, "", "", "", "", "", "обир в казино"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.DiscoverSeries(ctx, "", "", "", "", "", "", "", "0", "30"); err != nil {
		t.Fatal(err)
	}
	want := []string{"/discover-series обир в казино", "/discover-series-count обир в казино", "/discover-series "}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("downstream saw %q, want %q", got, want)
	}
}
