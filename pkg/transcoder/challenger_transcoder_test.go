package transcoder

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestChallenger_SubtitleBurnInSpecialFilenames(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()

	// Video filename with spaces, quotes, colons, brackets, and parentheses.
	videoName := "Movie: Part 1 [1080p] 'Director's Cut' (2024).mkv"
	videoPath := generateTestVideo(t, dir, videoName, 2, true)

	t.Run("SidecarTextWithSpacesQuotesColonsBrackets", func(t *testing.T) {
		subPath := filepath.Join(dir, "Movie: Part 1 [1080p] 'Director's Cut' (2024).en.srt")
		if err := os.WriteFile(subPath, []byte("1\n00:00:00,000 --> 00:00:01,500\nSpecial Name\n"), 0644); err != nil {
			t.Fatal(err)
		}

		sess, err := NewFfmpegSessionWithOptions(videoPath, 0, t.TempDir(), 101, TranscodeOptions{
			PlayMethod:         PlayMethodTranscode,
			SubtitleBurnInPath: subPath,
			Preset:             "ultrafast",
			SegmentDuration:    2,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer sess.Destroy()

		sess.Start()
		if !sess.WaitForSegment(0, 10*time.Second) {
			t.Fatalf("expected segment 0 for sidecar subtitle with special filename, args=%v", sess.BuildArgs("none"))
		}
	})

	t.Run("SidecarTextWithEqualsSign_Regression", func(t *testing.T) {
		// Regression test: escapeFFmpegFilterPath must escape '=' so ffmpeg filter option
		// parsing does not treat the path prefix before '=' as an unknown filter option.
		subPath := filepath.Join(dir, "E=MC2 [1080p].en.srt")
		if err := os.WriteFile(subPath, []byte("1\n00:00:00,000 --> 00:00:01,500\nEquals Sign\n"), 0644); err != nil {
			t.Fatal(err)
		}

		sess, err := NewFfmpegSessionWithOptions(videoPath, 0, t.TempDir(), 102, TranscodeOptions{
			PlayMethod:         PlayMethodTranscode,
			SubtitleBurnInPath: subPath,
			Preset:             "ultrafast",
			SegmentDuration:    2,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer sess.Destroy()

		args := sess.BuildArgs("none")
		cmd := exec.Command("ffmpeg", args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg failed for subtitle path containing '=': %v\nargs=%v\noutput:\n%s", err, args, string(out))
		}
	})

	t.Run("EmbeddedTextSubtitleBurnIn_ContainerStreamIndex_Regression", func(t *testing.T) {
		// In generateTestVideo(..., withSubtitle=true), stream 0=video, 1=audio, 2=subrip.
		// Regression test: SubtitleBurnInIndex=2 (container stream index) currently emits
		// subtitles=<path>:si=2, which fails because ffmpeg subtitles filter 'si' expects
		// the 0-based subtitle-only stream index (0), not container stream index (2).
		resp, err := FFprobe(videoPath)
		if err != nil {
			t.Fatalf("FFprobe failed: %v", err)
		}
		subContainerIdx := -1
		for _, st := range resp.Streams {
			if st.CodecType == "subtitle" {
				subContainerIdx = st.Index
				break
			}
		}
		if subContainerIdx != 2 {
			t.Fatalf("expected subtitle container stream index 2, got %d", subContainerIdx)
		}

		sess, err := NewFfmpegSessionWithOptions(videoPath, 0, t.TempDir(), 103, TranscodeOptions{
			PlayMethod:          PlayMethodTranscode,
			SubtitleBurnInIndex: &subContainerIdx,
			SubtitleBurnInCodec: "subrip",
			Preset:              "ultrafast",
			SegmentDuration:     2,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer sess.Destroy()

		args := sess.BuildArgs("none")
		cmd := exec.Command("ffmpeg", args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg failed burning in embedded text subtitle at container stream index %d: %v\nargs=%v\noutput:\n%s", subContainerIdx, err, args, string(out))
		}
	})
}

func TestChallenger_ImageSubtitleBurnInArgs(t *testing.T) {
	cacheDir := t.TempDir()

	for _, codec := range []string{"hdmv_pgs_subtitle", "pgs", "dvd_subtitle", "vobsub", "dvb_subtitle", "xsub"} {
		idx := 3
		sess, err := NewFfmpegSessionWithOptions("/media/Movie: Part 1 [1080p].mkv", 0, cacheDir, 1, TranscodeOptions{
			PlayMethod:          PlayMethodTranscode,
			MaxWidth:            1280,
			MaxHeight:           720,
			SubtitleBurnInIndex: &idx,
			SubtitleBurnInCodec: codec,
		})
		if err != nil {
			t.Fatalf("NewFfmpegSessionWithOptions(%s): %v", codec, err)
		}

		args := sess.BuildArgs("none")
		fcIdx := slices.Index(args, "-filter_complex")
		if fcIdx < 0 || fcIdx+1 >= len(args) {
			t.Fatalf("codec=%s: expected -filter_complex in args: %v", codec, args)
		}
		fcVal := args[fcIdx+1]
		if !strings.HasPrefix(fcVal, "[0:v][0:3]overlay") || !strings.Contains(fcVal, "scale=") || !strings.HasSuffix(fcVal, "[vout]") {
			t.Fatalf("codec=%s: unexpected filter_complex=%q", codec, fcVal)
		}
		if slices.Contains(args, "-vf") {
			t.Fatalf("codec=%s: must not emit -vf alongside -filter_complex: %v", codec, args)
		}
		if strings.Contains(strings.Join(args, " "), "subtitles=") {
			t.Fatalf("codec=%s: must never use text subtitles= filter: %v", codec, args)
		}

		vaapiArgs := sess.BuildArgs("vaapi")
		vaapiFCIdx := slices.Index(vaapiArgs, "-filter_complex")
		if vaapiFCIdx < 0 || !strings.Contains(vaapiArgs[vaapiFCIdx+1], ",format=nv12,hwupload[vout]") {
			t.Fatalf("codec=%s vaapi: expected nv12,hwupload in filter_complex: %v", codec, vaapiArgs)
		}
		if slices.Contains(vaapiArgs, "-hwaccel_output_format") {
			t.Fatalf("codec=%s vaapi: must not use -hwaccel_output_format vaapi when SW overlay filter is active", codec)
		}

		_ = sess.Destroy()
	}
}

func TestChallenger_HWAccelFallbackConcurrencyRace(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	videoPath := generateTestVideo(t, dir, "concurrent.mp4", 4, false)
	cacheDir := filepath.Join(dir, "cache")

	const workers = 4
	var wg sync.WaitGroup
	errs := make(chan error, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			sess, err := NewFfmpegSessionWithOptions(videoPath, 0, cacheDir, int64(200+id), TranscodeOptions{
				PlayMethod:      PlayMethodTranscode,
				HWAccel:         "vaapi",
				HWDevice:        fmt.Sprintf("/dev/dri/nonexistent_%d", id),
				Preset:          "ultrafast",
				SegmentDuration: 2,
			})
			if err != nil {
				errs <- err
				return
			}
			defer func() { _ = sess.Destroy() }()

			done := make(chan struct{})
			go func() {
				defer close(done)
				sess.Start()
			}()

			// Concurrently touch and read LastAccessed while fallback occurs.
			for j := 0; j < 5; j++ {
				sess.Touch()
				_ = sess.LastAccessed()
				time.Sleep(10 * time.Millisecond)
			}

			<-done
			sess.lock.Lock()
			usedFallback := sess.UsedSoftwareFallback
			sess.lock.Unlock()
			if !usedFallback {
				errs <- fmt.Errorf("worker %d: expected UsedSoftwareFallback=true", id)
				return
			}
			if !sess.WaitForSegment(0, 10*time.Second) {
				errs <- fmt.Errorf("worker %d: segment 0 not produced after fallback", id)
				return
			}
		}(i)
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

func TestChallenger_HLSPlaylistPercentEncodedTokens(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	videoPath := generateTestVideo(t, dir, "hls.mp4", 4, false)

	token := "eyJhbGciOiJIUzI1NiJ9.a%2Bb%3Dc%2Fd%2520e"
	pl, err := CreatePlaylistHLSFile(42, "sess%20id", videoPath, "", "token="+token)
	if err != nil {
		t.Fatalf("CreatePlaylistHLSFile failed: %v", err)
	}
	if strings.Contains(pl, "%!") {
		t.Fatalf("fmt formatting corruption in playlist:\n%s", pl)
	}
	wantURL := "/api/v1/media/42/streams/sess%20id/0/stream.ts?token=" + token
	if !strings.Contains(pl, wantURL) {
		t.Fatalf("expected %q in playlist:\n%s", wantURL, pl)
	}

	tmpl := "/jellyfin/Videos/abcd/hls1/sess-1/{segment}.ts?api_key=tok%2B1%2F2%3D%253A"
	jpl, err := CreatePlaylistHLSFileWithTemplate(videoPath, tmpl, 2)
	if err != nil {
		t.Fatalf("CreatePlaylistHLSFileWithTemplate failed: %v", err)
	}
	if strings.Contains(jpl, "%!") {
		t.Fatalf("fmt formatting corruption in template playlist:\n%s", jpl)
	}
	if !strings.Contains(jpl, "/jellyfin/Videos/abcd/hls1/sess-1/0.ts?api_key=tok%2B1%2F2%3D%253A") ||
		!strings.Contains(jpl, "/jellyfin/Videos/abcd/hls1/sess-1/1.ts?api_key=tok%2B1%2F2%3D%253A") {
		t.Fatalf("unexpected template playlist:\n%s", jpl)
	}
}

func TestChallenger_ExtractThumbnailEdgeCases(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()

	t.Run("SingleFrameShortClip_Regression", func(t *testing.T) {
		// 1-frame 25fps (0.04s) video: autoSeek picks 0.02s, ffmpeg exits 234 without
		// writing any frame, and ExtractThumbnail fails to fall back to seek=0.
		oneFrame := filepath.Join(dir, "oneframe.mp4")
		cmd := exec.Command(
			"ffmpeg", "-v", "error", "-y",
			"-f", "lavfi", "-i", "testsrc=duration=0.04:size=320x180:rate=25",
			"-pix_fmt", "yuv420p", "-c:v", "libx264", oneFrame,
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("create 1-frame video failed: %v\n%s", err, string(out))
		}

		thumbOut := filepath.Join(dir, "thumbs", "oneframe.jpg")
		if err := ExtractThumbnail(oneFrame, thumbOut, 0); err != nil {
			t.Fatalf("ExtractThumbnail failed on 0.04s 1-frame video: %v", err)
		}
		if info, err := os.Stat(thumbOut); err != nil || info.Size() == 0 {
			t.Fatalf("expected non-empty thumbnail at %s, err=%v", thumbOut, err)
		}
	})

	t.Run("AudioOnlyReturnsError", func(t *testing.T) {
		audioOnly := filepath.Join(dir, "audio.mp3")
		cmd := exec.Command(
			"ffmpeg", "-v", "error", "-y",
			"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
			audioOnly,
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("create audio-only file failed: %v\n%s", err, string(out))
		}

		thumbOut := filepath.Join(dir, "thumbs", "audio.jpg")
		if err := ExtractThumbnail(audioOnly, thumbOut, 0); err == nil {
			t.Fatalf("expected error extracting thumbnail from audio-only file, got nil")
		}
	})
}

func TestChallenger_SessionReapAndTempCleanup(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	videoPath := generateTestVideo(t, dir, "cleanup.mp4", 4, false)
	cacheDir := filepath.Join(dir, "cache")

	sess, err := NewFfmpegSessionWithOptions(videoPath, 0, cacheDir, 55, TranscodeOptions{
		PlayMethod:      PlayMethodTranscode,
		Preset:          "ultrafast",
		SegmentDuration: 2,
	})
	if err != nil {
		t.Fatal(err)
	}

	sess.Start()
	if !sess.WaitForSegment(0, 10*time.Second) {
		_ = sess.Destroy()
		t.Fatal("expected segment 0")
	}

	tp := sess.TranscodePath
	if _, err := os.Stat(tp); err != nil {
		_ = sess.Destroy()
		t.Fatalf("expected transcode dir %s to exist: %v", tp, err)
	}

	if err := sess.Destroy(); err != nil {
		t.Fatalf("Destroy failed: %v", err)
	}
	if _, err := os.Stat(tp); !os.IsNotExist(err) {
		t.Fatalf("expected transcode dir %s to be deleted by Destroy, err=%v", tp, err)
	}
}
