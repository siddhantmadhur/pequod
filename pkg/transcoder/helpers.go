package transcoder

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// CreatePlaylistHLSFile generates an HLS VOD playlist for the given source media file.
// If segmentURLPrefix is empty, it defaults to /api/v1/media/<mediaID>/streams/<sessionID>.
// queryParams is appended verbatim after '?' without passing through fmt.Sprintf.
func CreatePlaylistHLSFile(mediaID int64, sessionID string, sourcePath string, segmentURLPrefix string, queryParams string) (string, error) {
	if strings.TrimSpace(sourcePath) == "" {
		return "", errors.New("source path is required")
	}
	duration, err := GetLengthOfFile(sourcePath)
	if err != nil {
		return "", err
	}

	prefix := strings.TrimRight(strings.TrimSpace(segmentURLPrefix), "/")
	if prefix == "" {
		prefix = "/api/v1/media/" + strconv.FormatInt(mediaID, 10) + "/streams/" + sessionID
	}
	qp := strings.TrimPrefix(strings.TrimSpace(queryParams), "?")

	return buildHLSPlaylist(duration, 2, func(idx int) string {
		url := prefix + "/" + strconv.Itoa(idx) + "/stream.ts"
		if qp != "" {
			url += "?" + qp
		}
		return url
	}), nil
}

// CreatePlaylistHLSFileWithTemplate generates an HLS VOD playlist replacing "{segment}"
// in segmentURLTemplate with each segment's 0-based index.
func CreatePlaylistHLSFileWithTemplate(sourcePath string, segmentURLTemplate string, segmentDuration int) (string, error) {
	if strings.TrimSpace(sourcePath) == "" {
		return "", errors.New("source path is required")
	}
	if strings.TrimSpace(segmentURLTemplate) == "" {
		return "", errors.New("segment URL template is required")
	}
	if segmentDuration <= 0 {
		segmentDuration = 2
	}

	duration, err := GetLengthOfFile(sourcePath)
	if err != nil {
		return "", err
	}

	return buildHLSPlaylist(duration, segmentDuration, func(idx int) string {
		return strings.ReplaceAll(segmentURLTemplate, "{segment}", strconv.Itoa(idx))
	}), nil
}

func buildHLSPlaylist(totalDuration float64, segmentDuration int, urlForSegment func(idx int) string) string {
	if segmentDuration <= 0 {
		segmentDuration = 2
	}
	segStep := float64(segmentDuration)

	var sb strings.Builder
	sb.WriteString("#EXTM3U\n")
	sb.WriteString("#EXT-X-VERSION:3\n")
	sb.WriteString("#EXT-X-TARGETDURATION:")
	sb.WriteString(strconv.Itoa(segmentDuration))
	sb.WriteString("\n")
	sb.WriteString("#EXT-X-MEDIA-SEQUENCE:0\n")
	sb.WriteString("#EXT-X-PLAYLIST-TYPE:VOD\n")

	counter := totalDuration
	idx := 0
	for counter > 0.0005 {
		segLen := segStep
		if counter < segStep {
			segLen = counter
		}
		sb.WriteString(fmt.Sprintf("#EXTINF:%.6f,\n", segLen))
		sb.WriteString(urlForSegment(idx))
		sb.WriteByte('\n')
		counter -= segLen
		idx++
	}

	sb.WriteString("#EXT-X-ENDLIST\n")
	return sb.String()
}

func FormatTimestamp(seconds int64) string {
	if seconds < 0 {
		seconds = 0
	}
	d := time.Duration(seconds) * time.Second
	hours := math.Floor(d.Hours())
	minutes := math.Floor(d.Minutes()) - (hours * 60)
	secs := d.Seconds() - (hours * 3600) - (minutes * 60)
	return fmt.Sprintf("%.2d:%.2d:%.2d", int(hours), int(minutes), int(secs))
}
