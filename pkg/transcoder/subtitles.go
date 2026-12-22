package transcoder

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type SidecarSubtitle struct {
	FilePath  string
	Format    string
	Language  string
	Title     string
	IsDefault bool
	IsForced  bool
	IsSDH     bool
}

var supportedSidecarExts = map[string]string{
	".srt": "srt",
	".vtt": "vtt",
	".ass": "ass",
	".ssa": "ssa",
	".sub": "sub",
}

func IsImageSubtitleCodec(codec string) bool {
	switch strings.ToLower(strings.TrimSpace(codec)) {
	case "hdmv_pgs_subtitle", "pgssub", "pgs",
		"dvd_subtitle", "dvdsub", "vobsub",
		"dvb_subtitle", "dvbsub",
		"xsub":
		return true
	default:
		return false
	}
}

func ParseSidecarFilename(videoPath, subPath string) (SidecarSubtitle, bool) {
	if strings.TrimSpace(videoPath) == "" || strings.TrimSpace(subPath) == "" {
		return SidecarSubtitle{}, false
	}

	subExt := strings.ToLower(filepath.Ext(subPath))
	format, ok := supportedSidecarExts[subExt]
	if !ok {
		return SidecarSubtitle{}, false
	}

	videoFile := filepath.Base(videoPath)
	videoBase := strings.TrimSuffix(videoFile, filepath.Ext(videoFile))
	if videoBase == "" {
		return SidecarSubtitle{}, false
	}

	subFile := filepath.Base(subPath)
	subBase := strings.TrimSuffix(subFile, filepath.Ext(subFile))
	if !strings.HasPrefix(subBase, videoBase) {
		return SidecarSubtitle{}, false
	}

	remainder := strings.TrimPrefix(subBase, videoBase)
	if remainder != "" && !strings.HasPrefix(remainder, ".") {
		return SidecarSubtitle{}, false
	}

	result := SidecarSubtitle{
		FilePath: subPath,
		Format:   format,
	}

	if remainder == "" {
		return result, true
	}

	tokens := strings.Split(strings.TrimPrefix(remainder, "."), ".")
	var titleParts []string
	for _, tok := range tokens {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		low := strings.ToLower(tok)
		switch low {
		case "forced":
			result.IsForced = true
		case "sdh", "hi", "cc":
			result.IsSDH = true
		case "default":
			result.IsDefault = true
		default:
			if result.Language == "" && isLikelyLanguageCode(low) {
				result.Language = low
			} else {
				titleParts = append(titleParts, tok)
			}
		}
	}

	if len(titleParts) > 0 {
		result.Title = strings.Join(titleParts, " ")
	}

	return result, true
}

func isLikelyLanguageCode(s string) bool {
	if len(s) == 2 || len(s) == 3 {
		return isAllASCIILetters(s)
	}
	sep := "-"
	if strings.Contains(s, "_") {
		sep = "_"
	}
	parts := strings.Split(s, sep)
	if len(parts) == 2 && (len(parts[0]) == 2 || len(parts[0]) == 3) && isAllASCIILetters(parts[0]) {
		if len(parts[1]) >= 2 && len(parts[1]) <= 4 && isAllASCIIAlnum(parts[1]) {
			return true
		}
	}
	return false
}

func isAllASCIILetters(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 'a' || s[i] > 'z' {
			return false
		}
	}
	return true
}

func isAllASCIIAlnum(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

func FindSidecarSubtitles(videoPath string) ([]SidecarSubtitle, error) {
	if strings.TrimSpace(videoPath) == "" {
		return nil, fmt.Errorf("video path is required")
	}

	dir := filepath.Dir(videoPath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	var subs []SidecarSubtitle
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		candidate := filepath.Join(dir, entry.Name())
		if sub, ok := ParseSidecarFilename(videoPath, candidate); ok {
			subs = append(subs, sub)
		}
	}
	return subs, nil
}

func subtitleFFmpegFormat(targetFormat string) (string, string, error) {
	norm := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(targetFormat), "."))
	switch norm {
	case "vtt", "webvtt":
		return "vtt", "webvtt", nil
	case "srt":
		return "srt", "srt", nil
	case "ass", "ssa":
		return norm, "ass", nil
	default:
		return "", "", fmt.Errorf("unsupported subtitle format: %s", targetFormat)
	}
}

func ExtractEmbeddedSubtitle(videoPath string, streamIndex int, targetFormat string) ([]byte, error) {
	if strings.TrimSpace(videoPath) == "" {
		return nil, fmt.Errorf("video path is required")
	}
	if streamIndex < 0 {
		return nil, fmt.Errorf("invalid subtitle stream index: %d", streamIndex)
	}
	_, ffFmt, err := subtitleFFmpegFormat(targetFormat)
	if err != nil {
		return nil, err
	}

	var stdout, stderr bytes.Buffer
	cmd := exec.Command(
		"ffmpeg",
		"-v", "error",
		"-i", videoPath,
		"-map", fmt.Sprintf("0:%d", streamIndex),
		"-f", ffFmt,
		"pipe:1",
	)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("extract subtitle failed: %w: %s", err, msg)
		}
		return nil, fmt.Errorf("extract subtitle failed: %w", err)
	}
	return stdout.Bytes(), nil
}

func ConvertSubtitleFile(subPath string, targetFormat string) ([]byte, error) {
	if strings.TrimSpace(subPath) == "" {
		return nil, fmt.Errorf("subtitle path is required")
	}
	normTarget, ffFmt, err := subtitleFFmpegFormat(targetFormat)
	if err != nil {
		return nil, err
	}

	info, err := os.Stat(subPath)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("subtitle path is a directory: %s", subPath)
	}

	srcExt := strings.ToLower(strings.TrimPrefix(filepath.Ext(subPath), "."))
	if srcExt == normTarget {
		return os.ReadFile(subPath)
	}

	var stdout, stderr bytes.Buffer
	cmd := exec.Command(
		"ffmpeg",
		"-v", "error",
		"-i", subPath,
		"-f", ffFmt,
		"pipe:1",
	)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("convert subtitle failed: %w: %s", err, msg)
		}
		return nil, fmt.Errorf("convert subtitle failed: %w", err)
	}
	return stdout.Bytes(), nil
}
