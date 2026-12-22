package matcher

import (
	"errors"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/siddhantmadhur/pequod/pkg/content"
)

type ParsedMovie struct {
	Title string
	Year  int
}

type ParsedShow struct {
	SeriesTitle   string
	Year          int
	SeasonNumber  int
	EpisodeNumber int
}

var (
	combinedSERegex  = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s([0-9]{1,3})[\s._-]*e([0-9]{1,4})(?:[^0-9]|$)`)
	combinedXRegex   = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])([0-9]{1,2})x([0-9]{1,3})(?:[^0-9]|$)`)
	seasonOnlyRegex  = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:season[\s._-]*([0-9]{1,3})|s([0-9]{1,3}))(?:[^0-9]|$)`)
	episodeOnlyRegex = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:(?:episode|ep)[\s._-]*([0-9]{1,3})|e([0-9]{1,4}))(?:[^0-9]|$)`)

	seasonDirRegex     = regexp.MustCompile(`(?i)^(?:season[\s._-]*[0-9]+|s[0-9]{1,3}|specials)(?:$|[\s._(\[-])`)
	bracketedYearRegex = regexp.MustCompile(`[\(\[]\s*((?:19|20)[0-9]{2})(?:\s*[-–]\s*(?:(?:19|20)?[0-9]{2,4}))?\s*[\)\]]`)
	tokenYearRegex     = regexp.MustCompile(`^(?:19|20)[0-9]{2}$`)
	yearGroupRegex     = regexp.MustCompile(`^((?:19|20)[0-9]{2})-[A-Za-z0-9]+$`)
	trailingBracketTag = regexp.MustCompile(`\s*[\(\[][^\)\]]*[\)\]]`)
)

var mediaExtensions = map[string]bool{
	".mkv": true, ".mp4": true, ".avi": true, ".mov": true, ".m4v": true,
	".webm": true, ".ts": true, ".m2ts": true, ".mts": true, ".wmv": true,
	".flv": true, ".mpg": true, ".mpeg": true, ".vob": true, ".iso": true,
	".divx": true, ".ogm": true, ".3gp": true,
}

var qualityStopTokens = map[string]bool{
	"480p": true, "576p": true, "720p": true, "1080p": true, "1080i": true,
	"2160p": true, "4320p": true, "4k": true, "8k": true, "uhd": true,
	"hd": true, "sd": true, "fhd": true,
	"x264": true, "x265": true, "h264": true, "h265": true,
	"hevc": true, "avc": true, "av1": true, "vp9": true, "xvid": true, "divx": true,
	"bluray": true, "bdrip": true, "brrip": true, "webrip": true, "webdl": true,
	"web": true, "hdtv": true, "hdrip": true, "dvdrip": true, "dvd": true,
	"remux": true, "cam": true, "ts": true, "tc": true, "scr": true,
	"hdr": true, "hdr10": true, "hdr10+": true, "hdr10plus": true, "dv": true, "dolby": true,
	"atmos": true, "truehd": true, "dts": true, "aac": true, "ac3": true,
	"eac3": true, "ddp": true, "dd": true, "flac": true, "mp3": true,
	"10bit": true, "8bit": true, "proper": true, "repack": true, "rerip": true,
	"internal": true, "extended": true, "unrated": true, "theatrical": true,
	"imax": true, "multi": true, "dual": true, "subbed": true, "dubbed": true,
	"complete": true, "uncut": true,
}

func splitPathSegments(p string) []string {
	normalized := strings.ReplaceAll(p, "\\", "/")
	parts := strings.Split(normalized, "/")
	var segments []string
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" || trimmed == "." {
			continue
		}
		segments = append(segments, trimmed)
	}
	return segments
}

func stripMediaExtension(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if mediaExtensions[ext] {
		return strings.TrimSuffix(name, filepath.Ext(name))
	}
	return name
}

func SeriesData(fullPath string) (content.Show, error) {
	var show content.Show

	segments := splitPathSegments(fullPath)
	if len(segments) == 0 {
		return show, errors.New("no season or episode information found in path")
	}

	// Strip media extension from the last segment (filename).
	segments[len(segments)-1] = stripMediaExtension(segments[len(segments)-1])

	// Scan from innermost segment (filename) outward to parent folders.
	for i := len(segments) - 1; i >= 0; i-- {
		seg := segments[i]
		if m := combinedSERegex.FindStringSubmatch(seg); len(m) == 3 {
			if s, err := strconv.Atoi(m[1]); err == nil && show.SeasonNumber == 0 {
				show.SeasonNumber = s
			}
			if e, err := strconv.Atoi(m[2]); err == nil && show.EpisodeNumber == 0 {
				show.EpisodeNumber = e
			}
			if show.SeasonNumber != 0 && show.EpisodeNumber != 0 {
				return show, nil
			}
		}
		if m := combinedXRegex.FindStringSubmatch(seg); len(m) == 3 {
			if s, err := strconv.Atoi(m[1]); err == nil && show.SeasonNumber == 0 {
				show.SeasonNumber = s
			}
			if e, err := strconv.Atoi(m[2]); err == nil && show.EpisodeNumber == 0 {
				show.EpisodeNumber = e
			}
			if show.SeasonNumber != 0 && show.EpisodeNumber != 0 {
				return show, nil
			}
		}
	}

	// Fall back to separate season / episode markers from innermost outward.
	for i := len(segments) - 1; i >= 0; i-- {
		seg := segments[i]
		if show.EpisodeNumber == 0 {
			if m := episodeOnlyRegex.FindStringSubmatch(seg); len(m) >= 2 {
				epStr := firstNonEmpty(m[1:]...)
				if e, err := strconv.Atoi(epStr); err == nil {
					show.EpisodeNumber = e
				}
			}
		}
		if show.SeasonNumber == 0 {
			if m := seasonOnlyRegex.FindStringSubmatch(seg); len(m) >= 2 {
				sStr := firstNonEmpty(m[1:]...)
				if s, err := strconv.Atoi(sStr); err == nil {
					show.SeasonNumber = s
				}
			}
		}
		if show.SeasonNumber != 0 && show.EpisodeNumber != 0 {
			break
		}
	}

	if show.SeasonNumber == 0 && show.EpisodeNumber == 0 {
		return show, errors.New("no season or episode information found in path")
	}

	return show, nil
}

func ParseMovie(pathOrName string) ParsedMovie {
	trimmed := strings.TrimSpace(pathOrName)
	if trimmed == "" {
		return ParsedMovie{}
	}

	segments := splitPathSegments(trimmed)
	if len(segments) == 0 {
		return ParsedMovie{}
	}

	base := stripMediaExtension(segments[len(segments)-1])
	title, year := parseTitleAndYear(base)

	if len(segments) >= 2 {
		parent := segments[len(segments)-2]
		parentTitle, parentYear := parseTitleAndYear(parent)
		if year == 0 && parentYear > 0 {
			if title == "" || isGenericMovieName(title) || strings.EqualFold(title, parentTitle) {
				if parentTitle != "" {
					title = parentTitle
				}
				year = parentYear
			}
		} else if title == "" && parentTitle != "" {
			title = parentTitle
			if year == 0 {
				year = parentYear
			}
		}
	}

	return ParsedMovie{
		Title: title,
		Year:  year,
	}
}

func ParseShow(fullPath string) (ParsedShow, error) {
	showData, err := SeriesData(fullPath)
	if err != nil {
		return ParsedShow{}, err
	}

	segments := splitPathSegments(fullPath)
	if len(segments) == 0 {
		return ParsedShow{}, errors.New("no season or episode information found in path")
	}

	fileBase := stripMediaExtension(segments[len(segments)-1])
	filePrefix := extractShowPrefixBeforeMarker(fileBase)
	fileTitle, fileYear := parseTitleAndYear(filePrefix)

	// Find season directory (nearest directory above file matching seasonDirRegex).
	seasonDirIdx := -1
	for i := len(segments) - 2; i >= 0; i-- {
		if seasonDirRegex.MatchString(segments[i]) {
			seasonDirIdx = i
			break
		}
	}

	var seriesTitle string
	var year int

	if seasonDirIdx > 0 {
		// Directory immediately above the season folder is the series folder.
		showDirTitle, showDirYear := parseTitleAndYear(segments[seasonDirIdx-1])
		seriesTitle = showDirTitle
		year = showDirYear
		if year == 0 {
			year = fileYear
		}
		if seriesTitle == "" {
			seriesTitle = fileTitle
		}
	} else if len(segments) >= 2 && seasonDirIdx == -1 {
		parentDirTitle, parentDirYear := parseTitleAndYear(segments[len(segments)-2])
		if fileTitle == "" {
			seriesTitle = parentDirTitle
			year = parentDirYear
		} else if parentDirYear > 0 && strings.EqualFold(fileTitle, parentDirTitle) {
			seriesTitle = parentDirTitle
			year = parentDirYear
		} else {
			seriesTitle = fileTitle
			year = fileYear
		}
	} else {
		seriesTitle = fileTitle
		year = fileYear
	}

	return ParsedShow{
		SeriesTitle:   seriesTitle,
		Year:          year,
		SeasonNumber:  showData.SeasonNumber,
		EpisodeNumber: showData.EpisodeNumber,
	}, nil
}

func extractShowPrefixBeforeMarker(fileBase string) string {
	earliest := -1
	for _, re := range []*regexp.Regexp{combinedSERegex, combinedXRegex, episodeOnlyRegex} {
		if loc := re.FindStringIndex(fileBase); loc != nil {
			idx := loc[0]
			// If regex matched a leading separator character, keep up to that separator.
			if idx > 0 || (idx == 0 && len(fileBase) > 0 && !isAlphaNum(fileBase[0])) {
				// loc[0] is fine as cut point; trailing separators get cleaned later.
			}
			if earliest == -1 || idx < earliest {
				earliest = idx
			}
		}
	}
	if earliest == -1 {
		return ""
	}
	return strings.TrimSpace(fileBase[:earliest])
}

func parseTitleAndYear(raw string) (string, int) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", 0
	}

	var year int
	// First check for explicit parenthesized or bracketed year like "(2024)" or "[2012-2017]".
	if locs := bracketedYearRegex.FindAllStringSubmatchIndex(s, -1); len(locs) > 0 {
		last := locs[len(locs)-1]
		if y, err := strconv.Atoi(s[last[2]:last[3]]); err == nil {
			year = y
		}
		// Truncate everything from the year bracket onward (release tags often follow).
		s = strings.TrimSpace(s[:last[0]])
	}

	// Remove any remaining bracketed tags like [1080p], (720p Web-DL).
	s = trailingBracketTag.ReplaceAllString(s, " ")

	// Normalize common separators (dots, underscores) into spaces.
	s = strings.ReplaceAll(s, ".", " ")
	s = strings.ReplaceAll(s, "_", " ")

	fields := strings.Fields(s)
	if len(fields) == 0 {
		return "", year
	}

	// Check for quality/codec stop tokens.
	cutIdx := len(fields)
	for i := 0; i < len(fields); i++ {
		tok := strings.ToLower(strings.Trim(fields[i], "-,:;()[]"))
		// Handle hyphenated tokens like "web-dl", "blu-ray", "dts-hd".
		collapsedTok := strings.ReplaceAll(tok, "-", "")
		if qualityStopTokens[tok] || qualityStopTokens[collapsedTok] {
			cutIdx = i
			break
		}
		// Catch tokens like "ddp5", "h264", "h265" (and "x264-group" / "hevc-group").
		baseTok := strings.SplitN(tok, "-", 2)[0]
		if qualityStopTokens[baseTok] || strings.HasPrefix(baseTok, "ddp") || strings.HasPrefix(baseTok, "h264") || strings.HasPrefix(baseTok, "h265") {
			cutIdx = i
			break
		}
	}

	fields = fields[:cutIdx]

	// If year was not found in brackets, scan remaining fields for a loose year after index 0.
	if year == 0 && len(fields) > 1 {
		lastYearIdx := -1
		for i := 1; i < len(fields); i++ {
			cleaned := strings.Trim(fields[i], "-,:;()[]")
			if tokenYearRegex.MatchString(cleaned) {
				lastYearIdx = i
			} else if m := yearGroupRegex.FindStringSubmatch(cleaned); len(m) == 2 {
				lastYearIdx = i
			}
		}
		if lastYearIdx != -1 {
			cleaned := strings.Trim(fields[lastYearIdx], "-,:;()[]")
			if m := yearGroupRegex.FindStringSubmatch(cleaned); len(m) == 2 {
				cleaned = m[1]
			}
			if y, err := strconv.Atoi(cleaned); err == nil {
				year = y
			}
			fields = fields[:lastYearIdx]
		}
	}

	title := strings.Join(fields, " ")
	title = strings.Trim(title, " -_,.;:")
	return title, year
}

func isGenericMovieName(title string) bool {
	switch strings.ToLower(strings.TrimSpace(title)) {
	case "movie", "film", "video", "feature", "main", "part1", "cd1":
		return true
	default:
		return false
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func isAlphaNum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}
