package transcoder

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

type FFprobeResponse struct {
	Streams []Stream `json:"streams"`
	Format  Format   `json:"format"`
}

type Format struct {
	Filename   string            `json:"filename"`
	NbStreams  int               `json:"nb_streams"`
	FormatName string            `json:"format_name"`
	Duration   string            `json:"duration"`
	Size       string            `json:"size"`
	BitRate    string            `json:"bit_rate"`
	ProbeScore int               `json:"probe_score"`
	Tags       map[string]string `json:"tags,omitempty"`
}

func (f *Format) UnmarshalJSON(data []byte) error {
	type formatAlias Format
	type rawFormat struct {
		formatAlias
		Duration json.RawMessage `json:"duration"`
		Size     json.RawMessage `json:"size"`
		BitRate  json.RawMessage `json:"bit_rate"`
	}
	var aux rawFormat
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*f = Format(aux.formatAlias)
	if v, err := parseJSONFlexString(aux.Duration); err != nil {
		return err
	} else if v != "" {
		f.Duration = v
	}
	if v, err := parseJSONFlexString(aux.Size); err != nil {
		return err
	} else if v != "" {
		f.Size = v
	}
	if v, err := parseJSONFlexString(aux.BitRate); err != nil {
		return err
	} else if v != "" {
		f.BitRate = v
	}
	return nil
}

func (f Format) DurationSeconds() float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(f.Duration), 64)
	if err != nil {
		return 0
	}
	return v
}

func (f Format) SizeBytes() int64 {
	v, err := strconv.ParseInt(strings.TrimSpace(f.Size), 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func (f Format) BitRateInt() int64 {
	v, err := strconv.ParseInt(strings.TrimSpace(f.BitRate), 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func (f Format) BitRateInt64() int64 {
	return f.BitRateInt()
}

type Stream struct {
	Index       int               `json:"index"`
	CodecName   string            `json:"codec_name"`
	Profile     string            `json:"profile"`
	CodecType   string            `json:"codec_type"`
	Width       int               `json:"width"`
	Height      int               `json:"height"`
	CodedWidth  int               `json:"coded_width"`
	CodedHeight int               `json:"coded_height"`
	PixFmt      string            `json:"pix_fmt"`
	Channels    int               `json:"channels"`
	SampleRate  string            `json:"sample_rate"`
	Duration    string            `json:"duration"`
	BitRate     string            `json:"bit_rate"`
	Tags        map[string]string `json:"tags,omitempty"`
	Disposition map[string]int    `json:"disposition,omitempty"`
}

func (s *Stream) UnmarshalJSON(data []byte) error {
	type streamAlias Stream
	type rawStream struct {
		streamAlias
		SampleRate json.RawMessage `json:"sample_rate"`
		Duration   json.RawMessage `json:"duration"`
		BitRate    json.RawMessage `json:"bit_rate"`
	}
	var aux rawStream
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*s = Stream(aux.streamAlias)
	if v, err := parseJSONFlexString(aux.SampleRate); err != nil {
		return err
	} else if v != "" {
		s.SampleRate = v
	}
	if v, err := parseJSONFlexString(aux.Duration); err != nil {
		return err
	} else if v != "" {
		s.Duration = v
	}
	if v, err := parseJSONFlexString(aux.BitRate); err != nil {
		return err
	} else if v != "" {
		s.BitRate = v
	}
	return nil
}

func (s Stream) tagValue(key string) string {
	if s.Tags == nil {
		return ""
	}
	if v, ok := s.Tags[key]; ok {
		return v
	}
	for k, v := range s.Tags {
		if strings.EqualFold(k, key) {
			return v
		}
	}
	return ""
}

func (s Stream) Language() string {
	return s.tagValue("language")
}

func (s Stream) LanguageTag() string {
	return s.Language()
}

func (s Stream) Title() string {
	return s.tagValue("title")
}

func (s Stream) TitleTag() string {
	return s.Title()
}

func (s Stream) IsDefault() bool {
	return s.Disposition != nil && s.Disposition["default"] != 0
}

func (s Stream) DefaultFlag() bool {
	return s.IsDefault()
}

func (s Stream) IsForced() bool {
	return s.Disposition != nil && s.Disposition["forced"] != 0
}

func (s Stream) ForcedFlag() bool {
	return s.IsForced()
}

func (s Stream) SampleRateInt() int {
	v, err := strconv.Atoi(strings.TrimSpace(s.SampleRate))
	if err != nil {
		return 0
	}
	return v
}

func (s Stream) BitRateInt() int64 {
	v, err := strconv.ParseInt(strings.TrimSpace(s.BitRate), 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func (s Stream) BitRateInt64() int64 {
	return s.BitRateInt()
}

func (s Stream) DurationSeconds() float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s.Duration), 64)
	if err != nil {
		return 0
	}
	return v
}

func (s Stream) PixelFormat() string {
	return s.PixFmt
}

func parseJSONFlexString(raw json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return "", err
		}
		return s, nil
	}
	return string(trimmed), nil
}

func FFprobe(path string) (FFprobeResponse, error) {
	var response FFprobeResponse
	if strings.TrimSpace(path) == "" {
		return response, fmt.Errorf("ffprobe: path is required")
	}
	var stderr bytes.Buffer
	cmd := exec.Command("ffprobe", "-v", "error", "-print_format", "json", "-show_format", "-show_streams", path)
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return response, fmt.Errorf("ffprobe failed: %w: %s", err, msg)
		}
		return response, err
	}
	err = json.Unmarshal(output, &response)
	return response, err
}

func GetLengthOfFile(path string) (float64, error) {
	if strings.TrimSpace(path) == "" {
		return 0, fmt.Errorf("ffprobe: path is required")
	}
	probe := exec.Command("ffprobe", "-i", path, "-show_entries", "format=duration", "-v", "quiet", "-of", "csv=p=0")
	output, err := probe.Output()
	if err != nil {
		return 0, err
	}
	trimmed := strings.TrimSpace(string(output))
	if trimmed == "" || trimmed == "N/A" {
		return 0, fmt.Errorf("ffprobe returned invalid duration %q", trimmed)
	}
	return strconv.ParseFloat(trimmed, 64)
}
