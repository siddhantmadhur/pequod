package content_test

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/siddhantmadhur/pequod/pkg/content"
	"github.com/siddhantmadhur/pequod/pkg/content/tmdb"
)

func TestNewClient_DisabledGracefulNoOp(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	client, err := content.NewClient(tmdb.Client{
		ApiKey:  "",
		BaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("unexpected client init error: %v", err)
	}

	if client.IsEnabled() {
		t.Fatal("expected IsEnabled() == false when ApiKey is empty")
	}
	if client.Authenticate() {
		t.Fatal("expected Authenticate() == false when ApiKey is empty")
	}

	movies, err := client.SearchMovies(content.SearchParam{Query: "Inception", Year: 2010})
	if err != nil || len(movies.Results) != 0 {
		t.Fatalf("expected empty movies and nil error, got %+v, err=%v", movies, err)
	}

	shows, err := client.SearchShows(content.SearchParam{Query: "Severance", Year: 2022})
	if err != nil || len(shows.Results) != 0 {
		t.Fatalf("expected empty shows and nil error, got %+v, err=%v", shows, err)
	}

	movie, err := client.GetMovieDetails(27205)
	if err != nil || movie.Id != 0 || movie.Title != "" {
		t.Fatalf("expected zero movie and nil error, got %+v, err=%v", movie, err)
	}

	show, err := client.GetShowDetails(95396)
	if err != nil || show.Id != 0 || show.Name != "" {
		t.Fatalf("expected zero show and nil error, got %+v, err=%v", show, err)
	}

	season, err := client.GetSeasonInformation(95396, 1)
	if err != nil || season.Id != 0 {
		t.Fatalf("expected zero season and nil error, got %+v, err=%v", season, err)
	}

	ep, err := client.GetEpisodeInformation(95396, 1, 1)
	if err != nil || ep.Id != 0 {
		t.Fatalf("expected zero episode and nil error, got %+v, err=%v", ep, err)
	}

	if err := client.Fetch(content.FetchParams{Endpoint: "/movie/11"}, nil); err == nil {
		t.Fatal("expected direct Fetch with empty ApiKey to return an error")
	}

	if got := hits.Load(); got != 0 {
		t.Fatalf("expected 0 HTTP requests when disabled, got %d", got)
	}
}
