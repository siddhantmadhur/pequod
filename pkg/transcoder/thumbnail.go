package transcoder

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

func ExtractThumbnail(videoPath string, outputPath string, seekSeconds float64) error {
	if strings.TrimSpace(videoPath) == "" {
		return fmt.Errorf("video path is required")
	}
	if strings.TrimSpace(outputPath) == "" {
		return fmt.Errorf("output path is required")
	}

	autoSeek := seekSeconds <= 0
	if autoSeek {
		dur, err := GetLengthOfFile(videoPath)
		if err == nil && dur > 0 {
			seekSeconds = dur * 0.10
			if seekSeconds < 1.0 {
				seekSeconds = 1.0
			}
			if seekSeconds >= dur {
				seekSeconds = dur * 0.5
			}
		} else {
			seekSeconds = 1.0
		}
	}

	if err := os.MkdirAll(filepath.Dir(outputPath), 0755); err != nil {
		return err
	}

	triedZero := false
	if err := runThumbnailFFmpeg(videoPath, outputPath, seekSeconds); err != nil {
		if autoSeek && seekSeconds > 0 {
			triedZero = true
			if err2 := runThumbnailFFmpeg(videoPath, outputPath, 0); err2 != nil {
				return err2
			}
		} else {
			return err
		}
	}

	if info, err := os.Stat(outputPath); err != nil || info.Size() == 0 {
		if autoSeek && seekSeconds > 0 && !triedZero {
			if err2 := runThumbnailFFmpeg(videoPath, outputPath, 0); err2 != nil {
				return err2
			}
			if info2, err2 := os.Stat(outputPath); err2 != nil || info2.Size() == 0 {
				return fmt.Errorf("ffmpeg did not produce thumbnail at %s", outputPath)
			}
			return nil
		}
		return fmt.Errorf("ffmpeg did not produce thumbnail at %s", outputPath)
	}

	return nil
}

func runThumbnailFFmpeg(videoPath, outputPath string, seekSeconds float64) error {
	var stderr bytes.Buffer
	cmd := exec.Command(
		"ffmpeg",
		"-v", "error",
		"-ss", strconv.FormatFloat(seekSeconds, 'f', 3, 64),
		"-i", videoPath,
		"-vframes", "1",
		"-q:v", "2",
		"-pix_fmt", "yuvj420p",
		"-y", outputPath,
	)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fmt.Errorf("extract thumbnail failed: %w: %s", err, msg)
		}
		return fmt.Errorf("extract thumbnail failed: %w", err)
	}
	return nil
}
