package tmdb

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/siddhantmadhur/pequod/pkg/content"
)

func TestSearchMovieAndShow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/search/movie":
			if got := r.URL.Query().Get("query"); got != "star wars: empire & strikes" {
				t.Fatalf("unexpected decoded movie query: %q", got)
			}
			if got := r.URL.Query().Get("primary_release_year"); got != "1980" {
				t.Fatalf("unexpected primary_release_year: %q", got)
			}
			_, _ = w.Write([]byte(`{
				"page": 1,
				"results": [{
					"id": 1891,
					"title": "The Empire Strikes Back",
					"release_date": "1980-05-20",
					"poster_path": "/poster.jpg",
					"vote_average": 8.4
				}]
			}`))
		case "/search/tv":
			if got := r.URL.Query().Get("query"); got != "modern family" {
				t.Fatalf("unexpected decoded show query: %q", got)
			}
			if got := r.URL.Query().Get("first_air_date_year"); got != "2009" {
				t.Fatalf("unexpected first_air_date_year: %q", got)
			}
			_, _ = w.Write([]byte(`{
				"page": 1,
				"results": [{
					"id": 1421,
					"name": "Modern Family",
					"first_air_date": "2009-09-23",
					"poster_path": "/mf.jpg",
					"vote_average": 7.9
				}]
			}`))
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := Client{ApiKey: "test-token", BaseURL: srv.URL}

	movies, err := c.SearchMovies(content.SearchParam{
		Query: "star wars: empire & strikes",
		Year:  1980,
	})
	if err != nil {
		t.Fatalf("SearchMovies error: %v", err)
	}
	if len(movies.Results) != 1 || movies.Results[0].Title != "The Empire Strikes Back" || movies.Results[0].VoteAverage != 8.4 {
		t.Fatalf("unexpected movie search result: %+v", movies)
	}

	shows, err := c.SearchShows(content.SearchParam{
		Query: "modern family",
		Year:  2009,
	})
	if err != nil {
		t.Fatalf("SearchShows error: %v", err)
	}
	if len(shows.Results) != 1 || shows.Results[0].Name != "Modern Family" || shows.Results[0].FirstAirDate != "2009-09-23" {
		t.Fatalf("unexpected show search result: %+v", shows)
	}
}

func TestSearchEmptyQueryNoHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("should not make HTTP request for empty query")
	}))
	defer srv.Close()

	c := Client{ApiKey: "test-token", BaseURL: srv.URL}
	m, err := c.SearchMovies(content.SearchParam{Query: "   "})
	if err != nil || len(m.Results) != 0 {
		t.Fatalf("unexpected result for empty movie query: %+v, err=%v", m, err)
	}
	s, err := c.SearchShows(content.SearchParam{Query: ""})
	if err != nil || len(s.Results) != 0 {
		t.Fatalf("unexpected result for empty show query: %+v, err=%v", s, err)
	}
}
