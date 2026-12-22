package tmdb

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/siddhantmadhur/pequod/pkg/content"
)

func TestFetchAndGetFromId(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Fatalf("missing bearer header: %q", r.Header.Get("Authorization"))
		}
		if r.URL.Path != "/movie/11" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":11,"title":"Star Wars","runtime":121,"vote_average":8.2}`))
	}))
	defer srv.Close()

	c := Client{ApiKey: "test-token", BaseURL: srv.URL}

	var result struct {
		Id    int    `json:"id"`
		Title string `json:"title"`
	}
	if err := c.Fetch(content.FetchParams{Method: "GET", Endpoint: "/movie/11"}, &result); err != nil {
		t.Fatalf("unexpected Fetch error: %v", err)
	}
	if result.Title != "Star Wars" {
		t.Fatalf("expected Star Wars, got %s", result.Title)
	}

	movie, err := c.GetFromId(11)
	if err != nil {
		t.Fatalf("unexpected GetFromId error: %v", err)
	}
	if movie.Title != "Star Wars" || movie.Runtime != 121 {
		t.Fatalf("unexpected GetFromId result: %+v", movie)
	}
}

func TestGetMovieDetails_ExpandedFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/movie/27205" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("append_to_response"); got != "credits,release_dates,images" {
			t.Fatalf("unexpected append_to_response: %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id": 27205,
			"title": "Inception",
			"original_title": "Inception",
			"overview": "Dream heist",
			"tagline": "Your mind is the scene of the crime.",
			"release_date": "2010-07-15",
			"runtime": 148,
			"vote_average": 8.367,
			"imdb_id": "tt1375666",
			"poster_path": "/poster.jpg",
			"backdrop_path": "/backdrop.jpg",
			"genres": [{"id": 28, "name": "Action"}, {"id": 878, "name": "Science Fiction"}],
			"production_companies": [{"id": 923, "name": "Legendary Pictures"}],
			"credits": {
				"cast": [{"id": 6193, "name": "Leonardo DiCaprio", "character": "Cobb", "order": 0}],
				"crew": [{"id": 525, "name": "Christopher Nolan", "job": "Director", "department": "Directing"}]
			},
			"release_dates": {
				"results": [{
					"iso_3166_1": "US",
					"release_dates": [{"certification": "PG-13", "type": 3}]
				}]
			},
			"images": {
				"backdrops": [{"file_path": "/bd1.jpg", "width": 1920, "height": 1080}],
				"posters": [{"file_path": "/p1.jpg", "width": 1000, "height": 1500}],
				"logos": [{"file_path": "/logo.png", "width": 800, "height": 300, "iso_639_1": "en"}]
			}
		}`))
	}))
	defer srv.Close()

	c := Client{ApiKey: "test-token", BaseURL: srv.URL}
	m, err := c.GetMovieDetails(27205)
	if err != nil {
		t.Fatalf("GetMovieDetails error: %v", err)
	}
	if m.Title != "Inception" || m.Runtime != 148 || m.BackdropPath != "/backdrop.jpg" || m.VoteAverage < 8.3 {
		t.Fatalf("unexpected movie details: %+v", m)
	}
	if len(m.Credits.Cast) != 1 || m.Credits.Cast[0].Name != "Leonardo DiCaprio" {
		t.Fatalf("unexpected cast: %+v", m.Credits.Cast)
	}
	if len(m.Credits.Crew) != 1 || m.Credits.Crew[0].Job != "Director" {
		t.Fatalf("unexpected crew: %+v", m.Credits.Crew)
	}
	if len(m.ReleaseDates.Results) != 1 || m.ReleaseDates.Results[0].ReleaseDates[0].Certification != "PG-13" {
		t.Fatalf("unexpected release dates: %+v", m.ReleaseDates)
	}
	if len(m.Images.Logos) != 1 || m.Images.Logos[0].FilePath != "/logo.png" {
		t.Fatalf("unexpected images: %+v", m.Images)
	}
}

func TestGetShowSeasonEpisodeDetails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/tv/76479":
			if got := r.URL.Query().Get("append_to_response"); got != "credits,content_ratings,images" {
				t.Fatalf("unexpected append_to_response: %q", got)
			}
			_, _ = w.Write([]byte(`{
				"id": 76479,
				"name": "The Boys",
				"first_air_date": "2019-07-25",
				"vote_average": 8.5,
				"poster_path": "/boys.jpg",
				"backdrop_path": "/boys_bd.jpg",
				"genres": [{"id": 10765, "name": "Sci-Fi & Fantasy"}],
				"seasons": [{"id": 1, "name": "Season 1", "season_number": 1, "episode_count": 8}],
				"credits": {"cast": [{"id": 1, "name": "Karl Urban", "character": "Butcher"}]},
				"content_ratings": {"results": [{"iso_3166_1": "US", "rating": "TV-MA"}]},
				"images": {"logos": [{"file_path": "/boys_logo.png", "width": 500, "height": 200}]}
			}`))
		case "/tv/76479/season/2":
			_, _ = w.Write([]byte(`{
				"id": 154575,
				"name": "Season 2",
				"overview": "Season 2 overview",
				"poster_path": "/s2.jpg",
				"season_number": 2,
				"air_date": "2020-09-04",
				"episodes": [
					{"id": 101, "name": "The Big Ride", "season_number": 2, "episode_number": 1, "air_date": "2020-09-04", "still_path": "/ep1.jpg", "vote_average": 7.9, "runtime": 62}
				]
			}`))
		case "/tv/76479/season/2/episode/1":
			_, _ = w.Write([]byte(`{
				"id": 101,
				"name": "The Big Ride",
				"overview": "Episode 1 overview",
				"season_number": 2,
				"episode_number": 1,
				"air_date": "2020-09-04",
				"still_path": "/ep1.jpg",
				"vote_average": 7.9,
				"runtime": 62
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := Client{ApiKey: "test-token", BaseURL: srv.URL}

	show, err := c.GetShowDetails(76479)
	if err != nil {
		t.Fatalf("GetShowDetails error: %v", err)
	}
	if show.Name != "The Boys" || show.FirstAirDate != "2019-07-25" || show.BackdropPath != "/boys_bd.jpg" {
		t.Fatalf("unexpected show: %+v", show)
	}
	if len(show.ContentRatings.Results) != 1 || show.ContentRatings.Results[0].Rating != "TV-MA" {
		t.Fatalf("unexpected content ratings: %+v", show.ContentRatings)
	}
	if len(show.Seasons) != 1 || show.Seasons[0].SeasonNumber != 1 {
		t.Fatalf("unexpected seasons: %+v", show.Seasons)
	}

	season, err := c.GetSeasonInformation(76479, 2)
	if err != nil {
		t.Fatalf("GetSeasonInformation error: %v", err)
	}
	if season.Name != "Season 2" || season.SeasonNumber != 2 || len(season.Episodes) != 1 || season.Episodes[0].Runtime != 62 {
		t.Fatalf("unexpected season: %+v", season)
	}

	ep, err := c.GetEpisodeInformation(76479, 2, 1)
	if err != nil {
		t.Fatalf("GetEpisodeInformation error: %v", err)
	}
	if ep.Name != "The Big Ride" || ep.EpisodeNumber != 1 || ep.StillPath != "/ep1.jpg" || ep.Runtime != 62 {
		t.Fatalf("unexpected episode: %+v", ep)
	}

	if _, err := c.GetSeasonInformation(76479, 99); err == nil {
		t.Fatal("expected error for 404 response")
	}
}
