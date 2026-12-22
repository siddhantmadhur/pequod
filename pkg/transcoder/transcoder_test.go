package transcoder

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func requireFFmpeg(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
}

func generateTestVideo(t *testing.T, dir string, name string, durationSec float64, withSubtitle bool) string {
	t.Helper()
	requireFFmpeg(t)

	durStr := strconv.FormatFloat(durationSec, 'f', 2, 64)
	outPath := filepath.Join(dir, name)
	args := []string{
		"-v", "error",
		"-f", "lavfi", "-i", "testsrc=duration=" + durStr + ":size=320x180:rate=24",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=" + durStr,
	}
	if withSubtitle {
		srtPath := filepath.Join(dir, "input_sub.srt")
		srtContent := "1\n00:00:00,000 --> 00:00:01,500\nHello Pequod\n\n2\n00:00:02,000 --> 00:00:03,500\nSecond Line\n"
		if err := os.WriteFile(srtPath, []byte(srtContent), 0644); err != nil {
			t.Fatalf("write srt: %v", err)
		}
		args = append(args, "-i", srtPath, "-c:v", "libx264", "-c:a", "aac", "-c:s", "subrip", "-metadata:s:s:0", "language=eng", "-metadata:s:s:0", "title=English")
	} else {
		args = append(args, "-c:v", "libx264", "-c:a", "aac")
	}
	args = append(args, "-y", outPath)

	cmd := exec.Command("ffmpeg", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate test video failed: %v\n%s", err, string(out))
	}
	return outPath
}

func TestFFprobeJSONParsingAndHelpers(t *testing.T) {
	raw := `{
		"streams": [
			{
				"index": 0,
				"codec_name": "h264",
				"profile": "High",
				"codec_type": "video",
				"width": 1920,
				"height": 1080,
				"pix_fmt": "yuv420p",
				"duration": "120.5",
				"bit_rate": "5000000",
				"disposition": {"default": 1, "forced": 0},
				"tags": {"LANGUAGE": "eng", "Title": "Main Video"}
			},
			{
				"index": 1,
				"codec_name": "aac",
				"codec_type": "audio",
				"channels": 2,
				"sample_rate": 48000,
				"bit_rate": 192000,
				"disposition": {"default": 0, "forced": 1},
				"tags": {"language": "jpn", "title": "Japanese Stereo"}
			}
		],
		"format": {
			"filename": "movie.mkv",
			"nb_streams": 2,
			"format_name": "matroska,webm",
			"duration": 120.5,
			"size": 75000000,
			"bit_rate": "5200000"
		}
	}`

	var resp FFprobeResponse
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatalf("unmarshal ffprobe json: %v", err)
	}

	if resp.Format.NbStreams != 2 || resp.Format.FormatName != "matroska,webm" {
		t.Fatalf("unexpected format: %+v", resp.Format)
	}
	if resp.Format.DurationSeconds() != 120.5 {
		t.Fatalf("expected duration 120.5, got %v", resp.Format.DurationSeconds())
	}
	if resp.Format.SizeBytes() != 75000000 {
		t.Fatalf("expected size 75000000, got %d", resp.Format.SizeBytes())
	}
	if resp.Format.BitRateInt() != 5200000 || resp.Format.BitRateInt64() != 5200000 {
		t.Fatalf("expected bitrate 5200000, got %d", resp.Format.BitRateInt())
	}

	if len(resp.Streams) != 2 {
		t.Fatalf("expected 2 streams, got %d", len(resp.Streams))
	}

	v := resp.Streams[0]
	if v.PixFmt != "yuv420p" || v.PixelFormat() != "yuv420p" {
		t.Fatalf("expected pix_fmt yuv420p, got %q", v.PixFmt)
	}
	if !v.IsDefault() || !v.DefaultFlag() || v.IsForced() || v.ForcedFlag() {
		t.Fatalf("unexpected video disposition: %+v", v.Disposition)
	}
	if v.Language() != "eng" || v.LanguageTag() != "eng" {
		t.Fatalf("expected language eng, got %q", v.Language())
	}
	if v.Title() != "Main Video" || v.TitleTag() != "Main Video" {
		t.Fatalf("expected title Main Video, got %q", v.Title())
	}
	if v.DurationSeconds() != 120.5 || v.BitRateInt() != 5000000 || v.BitRateInt64() != 5000000 {
		t.Fatalf("unexpected video numeric helpers: dur=%v br=%d", v.DurationSeconds(), v.BitRateInt())
	}

	a := resp.Streams[1]
	if a.Channels != 2 || a.SampleRateInt() != 48000 || a.BitRateInt() != 192000 {
		t.Fatalf("unexpected audio parsed fields: channels=%d sr=%d br=%d", a.Channels, a.SampleRateInt(), a.BitRateInt())
	}
	if a.IsDefault() || !a.IsForced() || !a.ForcedFlag() {
		t.Fatalf("unexpected audio disposition: %+v", a.Disposition)
	}
	if a.Language() != "jpn" || a.Title() != "Japanese Stereo" {
		t.Fatalf("unexpected audio tags: lang=%q title=%q", a.Language(), a.Title())
	}
}

func TestBuildArgsModesAndHWAccel(t *testing.T) {
	cacheDir := t.TempDir()
	audioIdx := 2

	t.Run("DefaultConstructorStreamURL", func(t *testing.T) {
		s, err := NewFfmpegSession("", "/media/movie.mkv", 0, cacheDir, 42)
		if err != nil {
			t.Fatalf("NewFfmpegSession failed: %v", err)
		}
		if s.StreamURL != "/api/v1/media/42/streams/"+s.ID+"/master.m3u8" {
			t.Fatalf("unexpected StreamURL: %q", s.StreamURL)
		}
		if s.Preset != "veryfast" {
			t.Fatalf("expected default preset veryfast, got %q", s.Preset)
		}
		_ = s.Destroy()
	})

	t.Run("Remux", func(t *testing.T) {
		s, err := NewFfmpegSessionWithOptions("/media/movie.mkv", 10, cacheDir, 1, TranscodeOptions{
			PlayMethod:       PlayMethodRemux,
			AudioStreamIndex: &audioIdx,
			AudioCodec:       "aac",
			SegmentDuration:  2,
		})
		if err != nil {
			t.Fatalf("new session: %v", err)
		}
		defer s.Destroy()

		args := s.BuildArgs("none")
		joined := strings.Join(args, " ")
		if !strings.Contains(joined, "-c:v copy") {
			t.Fatalf("expected -c:v copy in remux args: %s", joined)
		}
		if !strings.Contains(joined, "-c:a aac") {
			t.Fatalf("expected -c:a aac in remux args: %s", joined)
		}
		if !strings.Contains(joined, "-map 0:2") {
			t.Fatalf("expected -map 0:2 in remux args: %s", joined)
		}
		if !strings.Contains(joined, "-ss 00:00:10") {
			t.Fatalf("expected -ss 00:00:10 in remux args: %s", joined)
		}
		if strings.Contains(joined, "-to 00:00:00") {
			t.Fatalf("unexpected -to 00:00:00 in args: %s", joined)
		}
	})

	t.Run("TranscodeSWWithScalingAndBitrate", func(t *testing.T) {
		s, err := NewFfmpegSessionWithOptions("/media/movie.mkv", 0, cacheDir, 1, TranscodeOptions{
			PlayMethod:       PlayMethodTranscode,
			MaxBitrate:       2500000,
			MaxWidth:         1280,
			MaxHeight:        720,
			AudioStreamIndex: &audioIdx,
			Preset:           "fast",
			SegmentDuration:  4,
		})
		if err != nil {
			t.Fatalf("new session: %v", err)
		}
		defer s.Destroy()

		args := s.BuildArgs("none")
		joined := strings.Join(args, " ")
		for _, want := range []string{
			"-c:v libx264",
			"-preset fast",
			"-b:v 2500000",
			"-maxrate 2500000",
			"-bufsize 5000000",
			"-map 0:v:0",
			"-map 0:2",
			"force_original_aspect_ratio=decrease",
			"trunc(iw/2)*2:trunc(ih/2)*2",
			"-hls_time 4",
		} {
			if !strings.Contains(joined, want) {
				t.Fatalf("missing %q in args: %s", want, joined)
			}
		}
	})

	t.Run("HWAccelVariants", func(t *testing.T) {
		cases := []struct {
			hw   string
			want []string
		}{
			{"vaapi", []string{"-hwaccel vaapi", "-hwaccel_device /dev/dri/renderD128", "-c:v h264_vaapi", "scale_vaapi"}},
			{"nvenc", []string{"-hwaccel cuda", "-c:v h264_nvenc"}},
			{"qsv", []string{"-hwaccel qsv", "-c:v h264_qsv"}},
			{"videotoolbox", []string{"-hwaccel videotoolbox", "-c:v h264_videotoolbox"}},
			{"none", []string{"-c:v libx264"}},
		}
		for _, tc := range cases {
			s, err := NewFfmpegSessionWithOptions("/media/movie.mkv", 0, cacheDir, 1, TranscodeOptions{
				PlayMethod: PlayMethodTranscode,
				MaxWidth:   1280,
				MaxHeight:  720,
				HWAccel:    tc.hw,
			})
			if err != nil {
				t.Fatalf("new session (%s): %v", tc.hw, err)
			}
			args := s.BuildArgs(tc.hw)
			joined := strings.Join(args, " ")
			for _, w := range tc.want {
				if !strings.Contains(joined, w) {
					t.Fatalf("hw=%s missing %q in %s", tc.hw, w, joined)
				}
			}
			_ = s.Destroy()
		}
	})

	t.Run("ImageSubtitleOverlayVsTextEscaping", func(t *testing.T) {
		pgsIdx := 3
		sImg, err := NewFfmpegSessionWithOptions("/media/movie.mkv", 0, cacheDir, 1, TranscodeOptions{
			PlayMethod:          PlayMethodTranscode,
			MaxWidth:            1280,
			MaxHeight:           720,
			SubtitleBurnInIndex: &pgsIdx,
			SubtitleBurnInCodec: "hdmv_pgs_subtitle",
		})
		if err != nil {
			t.Fatalf("new session: %v", err)
		}
		defer sImg.Destroy()

		imgArgs := sImg.BuildArgs("none")
		imgJoined := strings.Join(imgArgs, " ")
		if !strings.Contains(imgJoined, "-filter_complex [0:v][0:3]overlay") {
			t.Fatalf("expected overlay filter_complex for image subtitle, got: %s", imgJoined)
		}
		if !strings.Contains(imgJoined, "-map [vout]") {
			t.Fatalf("expected -map [vout], got: %s", imgJoined)
		}
		if strings.Contains(imgJoined, "subtitles=") {
			t.Fatalf("must NOT use subtitles= for image subtitle codec, got: %s", imgJoined)
		}

		sTxt, err := NewFfmpegSessionWithOptions("/media/movie.mkv", 0, cacheDir, 1, TranscodeOptions{
			PlayMethod:         PlayMethodTranscode,
			SubtitleBurnInPath: `/media/Show [2024]/S01:E01's\sub.srt`,
		})
		if err != nil {
			t.Fatalf("new session: %v", err)
		}
		defer sTxt.Destroy()

		txtArgs := sTxt.BuildArgs("none")
		vfIdx := slices.Index(txtArgs, "-vf")
		if vfIdx < 0 || vfIdx+1 >= len(txtArgs) {
			t.Fatalf("expected -vf in text subtitle args: %v", txtArgs)
		}
		vfVal := txtArgs[vfIdx+1]
		if !strings.HasPrefix(vfVal, "subtitles=") {
			t.Fatalf("expected subtitles= in -vf, got %q", vfVal)
		}
		for _, escapedSeq := range []string{`\:`, `\\`, `\'`, `\[`, `\]`} {
			if !strings.Contains(vfVal, escapedSeq) {
				t.Fatalf("expected escaped sequence %q in %q", escapedSeq, vfVal)
			}
		}
	})
}

func TestCreatePlaylistHLSFileAndTemplate(t *testing.T) {
	dir := t.TempDir()
	videoPath := generateTestVideo(t, dir, "sample.mp4", 5, false)

	playlist, err := CreatePlaylistHLSFile(77, "sess-123", videoPath, "", "token=abc%20def%3D&foo=bar")
	if err != nil {
		t.Fatalf("CreatePlaylistHLSFile failed: %v", err)
	}
	if strings.Contains(playlist, "localhost:8080") || strings.Contains(playlist, "http://") {
		t.Fatalf("playlist must not hardcode localhost: %s", playlist)
	}
	if strings.Contains(playlist, "%!") {
		t.Fatalf("playlist has fmt formatting error from %%-encoded query string: %s", playlist)
	}
	if !strings.Contains(playlist, "/api/v1/media/77/streams/sess-123/0/stream.ts?token=abc%20def%3D&foo=bar") {
		t.Fatalf("expected default relative segment URL with query params, got:\n%s", playlist)
	}
	if !strings.Contains(playlist, "#EXT-X-ENDLIST") {
		t.Fatalf("missing #EXT-X-ENDLIST:\n%s", playlist)
	}

	tmpl := "/jellyfin/Videos/uuid123/hls1/sess-123/{segment}.ts?api_key=tok%2B1%3D"
	jPlaylist, err := CreatePlaylistHLSFileWithTemplate(videoPath, tmpl, 2)
	if err != nil {
		t.Fatalf("CreatePlaylistHLSFileWithTemplate failed: %v", err)
	}
	if strings.Contains(jPlaylist, "%!") {
		t.Fatalf("template playlist has fmt formatting error: %s", jPlaylist)
	}
	if !strings.Contains(jPlaylist, "/jellyfin/Videos/uuid123/hls1/sess-123/0.ts?api_key=tok%2B1%3D") {
		t.Fatalf("unexpected template playlist output:\n%s", jPlaylist)
	}
	if !strings.Contains(jPlaylist, "/jellyfin/Videos/uuid123/hls1/sess-123/2.ts?api_key=tok%2B1%3D") {
		t.Fatalf("expected 3 segments for 5s video:\n%s", jPlaylist)
	}
}

func TestSidecarParsingAndDiscovery(t *testing.T) {
	dir := t.TempDir()
	videoPath := filepath.Join(dir, "The Matrix (1999).mkv")
	if err := os.WriteFile(videoPath, []byte("stub"), 0644); err != nil {
		t.Fatal(err)
	}

	subFiles := []string{
		"The Matrix (1999).en.srt",
		"The Matrix (1999).eng.forced.ass",
		"The Matrix (1999).es.sdh.default.vtt",
		"The Matrix (1999).fr.hi.srt",
		"The Matrix (1999) Sequel.en.srt", // must NOT match
		"The Matrix (1999).jpg",            // must NOT match
	}
	for _, f := range subFiles {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("1\n00:00:00,000 --> 00:00:01,000\nhi\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	subs, err := FindSidecarSubtitles(videoPath)
	if err != nil {
		t.Fatalf("FindSidecarSubtitles failed: %v", err)
	}
	if len(subs) != 4 {
		t.Fatalf("expected 4 sidecar subtitles, got %d: %+v", len(subs), subs)
	}

	byBase := make(map[string]SidecarSubtitle)
	for _, s := range subs {
		byBase[filepath.Base(s.FilePath)] = s
	}

	en := byBase["The Matrix (1999).en.srt"]
	if en.Language != "en" || en.Format != "srt" || en.IsForced || en.IsSDH || en.IsDefault {
		t.Fatalf("unexpected en sub: %+v", en)
	}
	forced := byBase["The Matrix (1999).eng.forced.ass"]
	if forced.Language != "eng" || forced.Format != "ass" || !forced.IsForced {
		t.Fatalf("unexpected forced sub: %+v", forced)
	}
	sdh := byBase["The Matrix (1999).es.sdh.default.vtt"]
	if sdh.Language != "es" || sdh.Format != "vtt" || !sdh.IsSDH || !sdh.IsDefault {
		t.Fatalf("unexpected sdh default sub: %+v", sdh)
	}
	hi := byBase["The Matrix (1999).fr.hi.srt"]
	if hi.Language != "fr" || !hi.IsSDH {
		t.Fatalf("unexpected hi sub: %+v", hi)
	}

	if !IsImageSubtitleCodec("hdmv_pgs_subtitle") || !IsImageSubtitleCodec("dvd_subtitle") {
		t.Fatal("expected PGS and DVD subtitles to be image codecs")
	}
	if IsImageSubtitleCodec("subrip") || IsImageSubtitleCodec("ass") || IsImageSubtitleCodec("webvtt") {
		t.Fatal("expected text codecs not to be image codecs")
	}
}

func TestRealFFprobeSubtitlesThumbnailAndHLS(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	videoPath := generateTestVideo(t, dir, "test.mkv", 4, true)

	// 1. FFprobe
	resp, err := FFprobe(videoPath)
	if err != nil {
		t.Fatalf("FFprobe failed: %v", err)
	}
	if len(resp.Streams) < 3 {
		t.Fatalf("expected at least 3 streams (video, audio, subtitle), got %d", len(resp.Streams))
	}
	if resp.Format.DurationSeconds() < 3.0 {
		t.Fatalf("expected ~4s duration, got %v", resp.Format.DurationSeconds())
	}
	subIdx := -1
	for _, st := range resp.Streams {
		if st.CodecType == "subtitle" {
			subIdx = st.Index
			if st.Language() != "eng" {
				t.Fatalf("expected subtitle language eng, got %q", st.Language())
			}
		}
	}
	if subIdx < 0 {
		t.Fatal("subtitle stream not found in ffprobe output")
	}

	// 2. ExtractEmbeddedSubtitle to vtt, srt, ass
	for _, fmtName := range []string{"vtt", "srt", "ass"} {
		data, err := ExtractEmbeddedSubtitle(videoPath, subIdx, fmtName)
		if err != nil {
			t.Fatalf("ExtractEmbeddedSubtitle(%s) failed: %v", fmtName, err)
		}
		if !strings.Contains(string(data), "Hello Pequod") {
			t.Fatalf("extracted %s missing expected text: %s", fmtName, string(data))
		}
	}

	// 3. ConvertSubtitleFile
	srtPath := filepath.Join(dir, "input_sub.srt")
	vttBytes, err := ConvertSubtitleFile(srtPath, "vtt")
	if err != nil {
		t.Fatalf("ConvertSubtitleFile failed: %v", err)
	}
	if !strings.Contains(string(vttBytes), "WEBVTT") || !strings.Contains(string(vttBytes), "Hello Pequod") {
		t.Fatalf("unexpected converted vtt: %s", string(vttBytes))
	}

	// 4. ExtractThumbnail (auto seek <= 0 and explicit)
	thumbAuto := filepath.Join(dir, "thumbs", "auto.jpg")
	if err := ExtractThumbnail(videoPath, thumbAuto, 0); err != nil {
		t.Fatalf("ExtractThumbnail auto failed: %v", err)
	}
	if info, err := os.Stat(thumbAuto); err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty thumbnail at %s: err=%v", thumbAuto, err)
	}

	// Short clip (<1s) thumbnail test
	shortVid := generateTestVideo(t, dir, "short.mp4", 0.5, false)
	thumbShort := filepath.Join(dir, "thumbs", "short.jpg")
	if err := ExtractThumbnail(shortVid, thumbShort, -1); err != nil {
		t.Fatalf("ExtractThumbnail short failed: %v", err)
	}
	if info, err := os.Stat(thumbShort); err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty short thumbnail: err=%v", err)
	}

	// 5. HLS generation + HW fallback + Destroy cleanup
	cacheDir := filepath.Join(dir, "cache")
	session, err := NewFfmpegSessionWithOptions(videoPath, 0, cacheDir, 99, TranscodeOptions{
		PlayMethod:      PlayMethodTranscode,
		HWAccel:         "vaapi",
		HWDevice:        "/dev/dri/nonexistent_device_for_test",
		Preset:          "ultrafast",
		SegmentDuration: 2,
	})
	if err != nil {
		t.Fatalf("NewFfmpegSessionWithOptions failed: %v", err)
	}

	session.Touch()
	if session.LastAccessed().IsZero() {
		t.Fatal("expected non-zero LastAccessed")
	}

	session.Start()
	if !session.UsedSoftwareFallback {
		t.Fatal("expected UsedSoftwareFallback=true when nonexistent vaapi device failed")
	}
	if !session.WaitForSegment(0, 10*time.Second) {
		t.Fatal("expected segment 0 to be generated after software fallback")
	}

	transcodeDir := session.TranscodePath
	if err := session.Destroy(); err != nil {
		t.Fatalf("Destroy failed: %v", err)
	}
	if _, err := os.Stat(transcodeDir); !os.IsNotExist(err) {
		t.Fatalf("expected TranscodePath %s to be removed by Destroy", transcodeDir)
	}
}

func TestTextSubtitleBurnInRealFFmpeg(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	videoPath := generateTestVideo(t, dir, "burn.mp4", 2, false)

	subPath := filepath.Join(dir, "sub [test]:1's.srt")
	if err := os.WriteFile(subPath, []byte("1\n00:00:00,000 --> 00:00:01,500\nBurned\n"), 0644); err != nil {
		t.Fatal(err)
	}

	cacheDir := filepath.Join(dir, "cache")
	session, err := NewFfmpegSessionWithOptions(videoPath, 0, cacheDir, 5, TranscodeOptions{
		PlayMethod:         PlayMethodTranscode,
		MaxWidth:           240,
		MaxHeight:          180,
		SubtitleBurnInPath: subPath,
		Preset:             "ultrafast",
		SegmentDuration:    2,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Destroy()

	session.Start()
	if !session.WaitForSegment(0, 10*time.Second) {
		t.Fatal("expected segment 0 with burned-in escaped text subtitle")
	}
}

func TestConcurrentStartStopDestroyNoDeadlock(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	videoPath := generateTestVideo(t, dir, "race.mp4", 4, false)
	cacheDir := filepath.Join(dir, "cache")

	session, err := NewFfmpegSessionWithOptions(videoPath, 0, cacheDir, 10, TranscodeOptions{
		PlayMethod:      PlayMethodTranscode,
		HWAccel:         "vaapi",
		HWDevice:        "/dev/dri/nonexistent_device_for_test",
		Preset:          "ultrafast",
		SegmentDuration: 2,
	})
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		session.Start()
	}()
	go func() {
		defer wg.Done()
		time.Sleep(15 * time.Millisecond)
		session.Touch()
		_ = session.LastAccessed()
		session.Stop()
	}()
	go func() {
		defer wg.Done()
		time.Sleep(30 * time.Millisecond)
		_ = session.Destroy()
	}()
	wg.Wait()
}
