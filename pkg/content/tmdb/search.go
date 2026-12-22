package tmdb

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/siddhantmadhur/pequod/pkg/content"
)

func (t Client) SearchMovies(param content.SearchParam) (content.MovieSearchResponse, error) {
	if !t.IsEnabled() {
		return content.MovieSearchResponse{}, nil
	}

	query := strings.TrimSpace(param.Query)
	if query == "" {
		return content.MovieSearchResponse{}, nil
	}

	queries := []string{"query=" + url.QueryEscape(query)}
	if param.Year > 0 {
		queries = append(queries, fmt.Sprintf("primary_release_year=%d", param.Year))
	}

	var response content.MovieSearchResponse
	err := t.Fetch(content.FetchParams{
		Endpoint: "/search/movie",
		Queries:  queries,
	}, &response)
	if err != nil {
		return content.MovieSearchResponse{}, err
	}

	return response, nil
}

func (t Client) SearchShows(param content.SearchParam) (content.ShowSearchResponse, error) {
	if !t.IsEnabled() {
		return content.ShowSearchResponse{}, nil
	}

	query := strings.TrimSpace(param.Query)
	if query == "" {
		return content.ShowSearchResponse{}, nil
	}

	queries := []string{"query=" + url.QueryEscape(query)}
	if param.Year > 0 {
		queries = append(queries, fmt.Sprintf("first_air_date_year=%d", param.Year))
	}

	var response content.ShowSearchResponse
	err := t.Fetch(content.FetchParams{
		Endpoint: "/search/tv",
		Queries:  queries,
	}, &response)
	if err != nil {
		return content.ShowSearchResponse{}, err
	}

	return response, nil
}
