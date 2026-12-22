package content

type Client interface {
	IsEnabled() bool
	Fetch(FetchParams, any) error
	SearchMovies(SearchParam) (MovieSearchResponse, error)
	SearchShows(SearchParam) (ShowSearchResponse, error)
	GetMovieDetails(id int) (Movie, error)
	GetShowDetails(id int) (Show, error)
	GetSeasonInformation(seriesId int, seasonNo int) (SeriesDetails, error)
	GetEpisodeInformation(seriesId int, seasonNo int, episodeNo int) (SeriesDetails, error)
	Authenticate() bool
}

func NewClient(client Client) (Client, error) {
	return client, nil
}
