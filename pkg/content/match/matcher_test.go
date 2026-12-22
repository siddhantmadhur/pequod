package matcher_test

import (
	"testing"

	"github.com/siddhantmadhur/pequod/pkg/content/match"
)

func TestGrabbingShowData(t *testing.T) {
	tests := []struct {
		path            string
		expectedSeason  int
		expectedEpisode int
	}{
		{
			path:            "/Teenage Mutant NINJA TURTLES [2012-2017]/Season 1 (2012-13)/TMNT - S01 E01 - Rise of the Turtles, Part 1 (720p Web-DL).mp4",
			expectedSeason:  1,
			expectedEpisode: 1,
		},
		{
			path:            "/Teenage Mutant NINJA TURTLES [2012-2017]/Season 2 (2012-13)/TMNT - S02 E01 - Rise of the Turtles, Part 1 (720p Web-DL).mp4",
			expectedSeason:  2,
			expectedEpisode: 1,
		},
		{
			path:            "/Teenage Mutant NINJA TURTLES [2012-2017]/Season 1 (2012-13)/TMNT - S01 E03 - Rise of the Turtles, Part 1 (720p Web-DL).mp4",
			expectedSeason:  1,
			expectedEpisode: 3,
		},
		{
			path:            "/tv/Show Name/Show.Name.S01E02.1080p.mkv",
			expectedSeason:  1,
			expectedEpisode: 2,
		},
		{
			path:            "/tv/Show Name/Show.Name.1x02.mkv",
			expectedSeason:  1,
			expectedEpisode: 2,
		},
		{
			path:            "/tv/Show Name/Season 1/Episode 2.mkv",
			expectedSeason:  1,
			expectedEpisode: 2,
		},
		{
			path:            "/tv/Show Name/Show.Name.E02.mkv",
			expectedSeason:  0,
			expectedEpisode: 2,
		},
		{
			path:            "/tv/Long Running Show/Show.S12E105.720p.mkv",
			expectedSeason:  12,
			expectedEpisode: 105,
		},
		{
			path:            "Show S01/Show.S00E01.mkv",
			expectedSeason:  0,
			expectedEpisode: 1,
		},
		{
			path:            "Show S01/Season 0/Show.E02.mkv",
			expectedSeason:  0,
			expectedEpisode: 2,
		},
	}

	for _, tt := range tests {
		show, err := matcher.SeriesData(tt.path)
		if err != nil {
			t.Fatalf("unexpected error parsing %s: %v", tt.path, err)
		}
		if show.SeasonNumber != tt.expectedSeason {
			t.Errorf("expected season %d, got %d for %s", tt.expectedSeason, show.SeasonNumber, tt.path)
		}
		if show.EpisodeNumber != tt.expectedEpisode {
			t.Errorf("expected episode %d, got %d for %s", tt.expectedEpisode, show.EpisodeNumber, tt.path)
		}
	}
}

func TestSeriesData_ErrorsAndNonMatches(t *testing.T) {
	invalidPaths := []string{
		"/movies/Inception (2010)/Inception.2010.1920x1080.BluRay.x264.mkv",
		"/movies/Wall-E (2008)/Wall-E 2008 1080p.mkv",
		"/movies/Some.Movie.DTS5.1.HEVC.mkv",
		"",
	}

	for _, p := range invalidPaths {
		if show, err := matcher.SeriesData(p); err == nil {
			t.Errorf("expected error for %q, got %+v", p, show)
		}
	}
}

func TestParseMovie(t *testing.T) {
	tests := []struct {
		input string
		want  matcher.ParsedMovie
	}{
		{
			input: "/movies/Movie Name (2024)/Movie.Name.2024.1080p.mkv",
			want:  matcher.ParsedMovie{Title: "Movie Name", Year: 2024},
		},
		{
			input: "/movies/Movie.Name.2024.mkv",
			want:  matcher.ParsedMovie{Title: "Movie Name", Year: 2024},
		},
		{
			input: "The.Matrix.1999.2160p.UHD.BluRay.x265.HDR.DDP5.1-GROUP.mkv",
			want:  matcher.ParsedMovie{Title: "The Matrix", Year: 1999},
		},
		{
			input: "/movies/Blade Runner 2049 (2017)/Blade.Runner.2049.2017.WEB-DL.x264.mkv",
			want:  matcher.ParsedMovie{Title: "Blade Runner 2049", Year: 2017},
		},
		{
			input: "2001.A.Space.Odyssey.1968.1080p.BluRay.mkv",
			want:  matcher.ParsedMovie{Title: "2001 A Space Odyssey", Year: 1968},
		},
		{
			input: "/movies/Inception (2010)/Inception.1080p.mkv",
			want:  matcher.ParsedMovie{Title: "Inception", Year: 2010},
		},
		{
			input: "Spider-Man (2002)",
			want:  matcher.ParsedMovie{Title: "Spider-Man", Year: 2002},
		},
		{
			input: "Spider-Man",
			want:  matcher.ParsedMovie{Title: "Spider-Man", Year: 0},
		},
		{
			input: "Spirited.Away.1080p.BluRay.x264.mkv",
			want:  matcher.ParsedMovie{Title: "Spirited Away", Year: 0},
		},
	}

	for _, tt := range tests {
		got := matcher.ParseMovie(tt.input)
		if got != tt.want {
			t.Errorf("ParseMovie(%q) = %+v, want %+v", tt.input, got, tt.want)
		}
	}
}

func TestParseShow(t *testing.T) {
	tests := []struct {
		input string
		want  matcher.ParsedShow
	}{
		{
			input: "/tv/Show Name (2020)/Season 02/Show.Name.S02E05.1080p.mkv",
			want:  matcher.ParsedShow{SeriesTitle: "Show Name", Year: 2020, SeasonNumber: 2, EpisodeNumber: 5},
		},
		{
			input: "/tv/Show.Name.1x03.mkv",
			want:  matcher.ParsedShow{SeriesTitle: "Show Name", Year: 0, SeasonNumber: 1, EpisodeNumber: 3},
		},
		{
			input: "/Teenage Mutant NINJA TURTLES [2012-2017]/Season 1 (2012-13)/TMNT - S01 E01 - Rise of the Turtles, Part 1 (720p Web-DL).mp4",
			want:  matcher.ParsedShow{SeriesTitle: "Teenage Mutant NINJA TURTLES", Year: 2012, SeasonNumber: 1, EpisodeNumber: 1},
		},
		{
			input: "/tv/The Bear (2022)/Season 1/Episode 4.mkv",
			want:  matcher.ParsedShow{SeriesTitle: "The Bear", Year: 2022, SeasonNumber: 1, EpisodeNumber: 4},
		},
		{
			input: "/tv/Severance (2022)/S01E09.2160p.WEB-DL.mkv",
			want:  matcher.ParsedShow{SeriesTitle: "Severance", Year: 2022, SeasonNumber: 1, EpisodeNumber: 9},
		},
	}

	for _, tt := range tests {
		got, err := matcher.ParseShow(tt.input)
		if err != nil {
			t.Fatalf("ParseShow(%q) unexpected error: %v", tt.input, err)
		}
		if got != tt.want {
			t.Errorf("ParseShow(%q) = %+v, want %+v", tt.input, got, tt.want)
		}
	}

	if _, err := matcher.ParseShow("/tv/Not.An.Episode.2024.mkv"); err == nil {
		t.Fatal("expected error when no season/episode info is present")
	}
}
