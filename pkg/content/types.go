package content

type Genre struct {
	Id   int    `json:"id"`
	Name string `json:"name"`
}

type FetchParams struct {
	Method   string   `json:"method"`
	Endpoint string   `json:"endpoint"`
	Queries  []string `json:"queries"`
}

type ProductionCompany struct {
	Id            int    `json:"id"`
	Name          string `json:"name"`
	LogoPath      string `json:"logo_path,omitempty"`
	OriginCountry string `json:"origin_country,omitempty"`
}

type CastMember struct {
	Id                 int    `json:"id"`
	Name               string `json:"name"`
	Character          string `json:"character"`
	Order              int    `json:"order"`
	ProfilePath        string `json:"profile_path,omitempty"`
	KnownForDepartment string `json:"known_for_department,omitempty"`
}

type CrewMember struct {
	Id          int    `json:"id"`
	Name        string `json:"name"`
	Job         string `json:"job"`
	Department  string `json:"department"`
	ProfilePath string `json:"profile_path,omitempty"`
}

type Credits struct {
	Cast []CastMember `json:"cast"`
	Crew []CrewMember `json:"crew"`
}

type ImageAsset struct {
	FilePath    string  `json:"file_path"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	Iso6391     string  `json:"iso_639_1,omitempty"`
	AspectRatio float64 `json:"aspect_ratio,omitempty"`
	VoteAverage float64 `json:"vote_average,omitempty"`
}

type ImagesResponse struct {
	Backdrops []ImageAsset `json:"backdrops"`
	Posters   []ImageAsset `json:"posters"`
	Logos     []ImageAsset `json:"logos"`
}

type ReleaseDateEntry struct {
	Certification string `json:"certification"`
	ReleaseDate   string `json:"release_date"`
	Type          int    `json:"type"`
	Iso6391       string `json:"iso_639_1,omitempty"`
}

type ReleaseDatesCountry struct {
	Iso31661     string             `json:"iso_3166_1"`
	ReleaseDates []ReleaseDateEntry `json:"release_dates"`
}

type ReleaseDatesResponse struct {
	Results []ReleaseDatesCountry `json:"results"`
}

type ContentRatingEntry struct {
	Iso31661    string   `json:"iso_3166_1"`
	Rating      string   `json:"rating"`
	Descriptors []string `json:"descriptors,omitempty"`
}

type ContentRatingsResponse struct {
	Results []ContentRatingEntry `json:"results"`
}

type SeasonSummary struct {
	Id           int    `json:"id"`
	Name         string `json:"name"`
	Overview     string `json:"overview"`
	PosterPath   string `json:"poster_path"`
	SeasonNumber int    `json:"season_number"`
	EpisodeCount int    `json:"episode_count"`
	AirDate      string `json:"air_date"`
}

type EpisodeDetails struct {
	Id            int     `json:"id"`
	Name          string  `json:"name"`
	Overview      string  `json:"overview"`
	SeasonNumber  int     `json:"season_number"`
	EpisodeNumber int     `json:"episode_number"`
	AirDate       string  `json:"air_date"`
	StillPath     string  `json:"still_path"`
	VoteAverage   float64 `json:"vote_average"`
	Runtime       int     `json:"runtime"`
}

type Movie struct {
	Id                  int                  `json:"id"`
	Title               string               `json:"title"`
	Genres              []Genre              `json:"genres"`
	ImdbId              string               `json:"imdb_id"`
	OriginCountry       []string             `json:"origin_country"`
	Overview            string               `json:"overview"`
	OriginalLanguage    string               `json:"original_language"`
	OriginalTitle       string               `json:"original_title"`
	ReleaseDate         string               `json:"release_date"`
	Runtime             int                  `json:"runtime"`
	VoteAverage         float64              `json:"vote_average"`
	Status              string               `json:"status"`
	Tagline             string               `json:"tagline"`
	PosterPath          string               `json:"poster_path"`
	BackdropPath        string               `json:"backdrop_path"`
	Credits             Credits              `json:"credits"`
	ReleaseDates        ReleaseDatesResponse `json:"release_dates"`
	Images              ImagesResponse       `json:"images"`
	ProductionCompanies []ProductionCompany  `json:"production_companies,omitempty"`
}

type Show struct {
	Id                  int                    `json:"id"`
	Name                string                 `json:"name"`
	OriginalName        string                 `json:"original_name,omitempty"`
	Genres              []Genre                `json:"genres"`
	OriginCountry       []string               `json:"origin_country"`
	PosterPath          string                 `json:"poster_path"`
	BackdropPath        string                 `json:"backdrop_path"`
	Overview            string                 `json:"overview"`
	FirstAirDate        string                 `json:"first_air_date"`
	VoteAverage         float64                `json:"vote_average"`
	SeasonNumber        int                    `json:"season_number"`
	EpisodeNumber       int                    `json:"episode_number"`
	Credits             Credits                `json:"credits"`
	ContentRatings      ContentRatingsResponse `json:"content_ratings"`
	Images              ImagesResponse         `json:"images"`
	Seasons             []SeasonSummary        `json:"seasons"`
	ProductionCompanies []ProductionCompany    `json:"production_companies,omitempty"`
}

type MovieSearchResponse struct {
	Page    int     `json:"page"`
	Results []Movie `json:"results"`
}

type ShowSearchResponse struct {
	Page    int    `json:"page"`
	Results []Show `json:"results"`
}

type SearchParam struct {
	Query string `json:"query"`
	Year  int32  `json:"year"`
}

type SeriesDetails struct {
	Id            int              `json:"id"`
	Name          string           `json:"name"`
	Overview      string           `json:"overview"`
	PosterPath    string           `json:"poster_path"`
	SeasonNumber  int              `json:"season_number"`
	EpisodeNumber int              `json:"episode_number"`
	AirDate       string           `json:"air_date"`
	StillPath     string           `json:"still_path"`
	VoteAverage   float64          `json:"vote_average"`
	Runtime       int              `json:"runtime"`
	Episodes      []EpisodeDetails `json:"episodes"`
}
