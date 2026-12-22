package tmdb

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/siddhantmadhur/pequod/pkg/content"
)

const defaultBaseURL = "https://api.themoviedb.org/3"

var defaultHTTPClient = &http.Client{
	Timeout: 10 * time.Second,
}

type Client struct {
	ApiKey     string       `json:"api_read_access_token"`
	BaseURL    string       `json:"-"`
	HTTPClient *http.Client `json:"-"`
}

func (t Client) IsEnabled() bool {
	return strings.TrimSpace(t.ApiKey) != ""
}

func (t Client) baseURL() string {
	if trimmed := strings.TrimRight(strings.TrimSpace(t.BaseURL), "/"); trimmed != "" {
		return trimmed
	}
	return defaultBaseURL
}

func (t Client) httpClient() *http.Client {
	if t.HTTPClient != nil {
		return t.HTTPClient
	}
	return defaultHTTPClient
}

func (t Client) Fetch(params content.FetchParams, result any) error {
	if !t.IsEnabled() {
		return errors.New("TMDB API key is not configured")
	}

	method := params.Method
	if method == "" {
		method = http.MethodGet
	}

	endpoint := params.Endpoint
	if endpoint != "" && !strings.HasPrefix(endpoint, "/") {
		endpoint = "/" + endpoint
	}

	urlStr := t.baseURL() + endpoint
	if len(params.Queries) > 0 {
		urlStr += "?" + strings.Join(params.Queries, "&")
	}

	req, err := http.NewRequest(method, urlStr, nil)
	if err != nil {
		return err
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", strings.TrimSpace(t.ApiKey)))

	resp, err := t.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("TMDB API returned status code %d", resp.StatusCode)
	}

	if result == nil {
		return nil
	}

	return json.NewDecoder(resp.Body).Decode(result)
}

func (t Client) GetFromId(Id int) (content.Movie, error) {
	if !t.IsEnabled() {
		return content.Movie{}, nil
	}

	var result content.Movie
	err := t.Fetch(content.FetchParams{
		Endpoint: fmt.Sprintf("/movie/%d", Id),
	}, &result)
	if err != nil {
		return content.Movie{}, err
	}

	return result, nil
}

func (t Client) GetMovieDetails(id int) (content.Movie, error) {
	if !t.IsEnabled() {
		return content.Movie{}, nil
	}

	var result content.Movie
	err := t.Fetch(content.FetchParams{
		Endpoint: fmt.Sprintf("/movie/%d", id),
		Queries:  []string{"append_to_response=credits,release_dates,images"},
	}, &result)
	if err != nil {
		return content.Movie{}, err
	}

	return result, nil
}
