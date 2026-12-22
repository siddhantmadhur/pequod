package transcoder

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	PlayMethodDirectPlay = "DirectPlay"
	PlayMethodRemux      = "Remux"
	PlayMethodTranscode  = "Transcode"
)

type TranscodeOptions struct {
	PlayMethod          string
	MaxBitrate          int64
	MaxWidth            int
	MaxHeight           int
	VideoCodec          string
	AudioCodec          string
	AudioStreamIndex       *int
	SubtitleBurnInIndex    *int
	SubtitleBurnInSubIndex *int
	SubtitleBurnInCodec    string
	SubtitleBurnInPath     string
	HWAccel             string // "none" | "vaapi" | "nvenc" | "qsv" | "videotoolbox"
	HWDevice            string
	Preset              string
	SegmentDuration     int // default 2
}

type FfmpegSession struct {
	lock                  sync.Mutex
	ID                    string
	Proc                  *exec.Cmd
	Preset                string
	CurrentPlaybackSecond int64
	StopPlaybackSecond    int64
	CurrentPath           string
	TranscodePath         string
	MediaID               int64
	StreamURL             string
	LastSegment           int
	SegmentBuffer         *Segment
	KillSignal            chan bool

	Options              TranscodeOptions
	UserID               int64
	MediaUUID            string
	DeviceID             string
	ClientName           string
	CreatedAt            time.Time
	LastAccessAt         time.Time
	UsedSoftwareFallback bool

	runCtx    context.Context
	runCancel context.CancelFunc
	waitDone  chan struct{}
	destroyed bool
}

func NewFfmpegSession(preset string, sourcePath string, currentPlaybackSecond int64, cacheDir string, mediaID int64) (*FfmpegSession, error) {
	return NewFfmpegSessionWithOptions(sourcePath, currentPlaybackSecond, cacheDir, mediaID, TranscodeOptions{
		PlayMethod:      PlayMethodTranscode,
		Preset:          preset,
		HWAccel:         "none",
		SegmentDuration: 2,
	})
}

func NewFfmpegSessionWithOptions(sourcePath string, currentPlaybackSecond int64, cacheDir string, mediaID int64, opts TranscodeOptions) (*FfmpegSession, error) {
	if opts.Preset == "" {
		opts.Preset = "veryfast"
	}
	if opts.SegmentDuration <= 0 {
		opts.SegmentDuration = 2
	}
	if opts.HWAccel == "" {
		opts.HWAccel = "none"
	}
	if opts.PlayMethod == "" {
		opts.PlayMethod = PlayMethodTranscode
	}

	now := time.Now().UTC()
	id := uuid.NewString()
	transcodePath := filepath.Join(cacheDir, id)
	streamURL := fmt.Sprintf("/api/v1/media/%d/streams/%s/master.m3u8", mediaID, id)

	if err := os.MkdirAll(transcodePath, 0755); err != nil {
		log.Printf("[ERROR]: failed to create transcode path %s: %v\n", transcodePath, err)
		return nil, err
	}

	session := &FfmpegSession{
		ID:                    id,
		Preset:                opts.Preset,
		CurrentPlaybackSecond: currentPlaybackSecond,
		CurrentPath:           sourcePath,
		TranscodePath:         transcodePath,
		MediaID:               mediaID,
		StreamURL:             streamURL,
		KillSignal:            make(chan bool),
		Options:               opts,
		CreatedAt:             now,
		LastAccessAt:          now,
	}

	return session, nil
}

func (f *FfmpegSession) BuildArgs(hwAccel string) []string {
	f.lock.Lock()
	opts := f.Options
	preset := opts.Preset
	if preset == "" {
		preset = f.Preset
	}
	if preset == "" {
		preset = "veryfast"
	}
	currentPath := f.CurrentPath
	transcodePath := f.TranscodePath
	curSec := f.CurrentPlaybackSecond
	stopSec := f.StopPlaybackSecond
	f.lock.Unlock()

	segDur := opts.SegmentDuration
	if segDur <= 0 {
		segDur = 2
	}
	startNum := curSec / int64(segDur)
	playlistPath := filepath.Join(transcodePath, "master.m3u8")
	segPattern := filepath.Join(transcodePath, "master%d.ts")

	var args []string

	if opts.PlayMethod == PlayMethodRemux {
		if curSec > 0 {
			args = append(args, "-ss", FormatTimestamp(curSec))
		}
		if stopSec > curSec {
			args = append(args, "-to", FormatTimestamp(stopSec))
		}
		args = append(args, "-i", currentPath)
		args = append(args, "-map", "0:v:0")
		if opts.AudioStreamIndex != nil {
			args = append(args, "-map", fmt.Sprintf("0:%d", *opts.AudioStreamIndex))
		} else {
			args = append(args, "-map", "0:a:0?")
		}
		args = append(args, "-c:v", "copy")
		if opts.AudioCodec != "" && !strings.EqualFold(opts.AudioCodec, "copy") {
			args = append(args, "-c:a", opts.AudioCodec)
			if strings.EqualFold(opts.AudioCodec, "aac") {
				args = append(args, "-ac", "2")
			}
		} else {
			args = append(args, "-c:a", "copy")
		}
		args = append(args,
			"-start_number", strconv.FormatInt(startNum, 10),
			"-hls_playlist_type", "vod",
			"-hls_time", strconv.Itoa(segDur),
			"-hls_list_size", "0",
			"-hls_segment_filename", segPattern,
			"-f", "hls",
			"-y", playlistPath,
		)
		return args
	}

	if hwAccel == "" {
		hwAccel = opts.HWAccel
	}
	hw := strings.ToLower(strings.TrimSpace(hwAccel))
	if hw == "" {
		hw = "none"
	}

	isImageSub := opts.SubtitleBurnInIndex != nil && IsImageSubtitleCodec(opts.SubtitleBurnInCodec)
	hasTextSub := !isImageSub && (opts.SubtitleBurnInPath != "" || opts.SubtitleBurnInIndex != nil)
	needsSWFilter := isImageSub || hasTextSub

	switch hw {
	case "vaapi":
		dev := opts.HWDevice
		if dev == "" {
			dev = "/dev/dri/renderD128"
		}
		args = append(args, "-hwaccel", "vaapi", "-hwaccel_device", dev)
		if !needsSWFilter {
			args = append(args, "-hwaccel_output_format", "vaapi")
		}
	case "nvenc":
		args = append(args, "-hwaccel", "cuda")
		if opts.HWDevice != "" {
			args = append(args, "-hwaccel_device", opts.HWDevice)
		}
	case "qsv":
		args = append(args, "-hwaccel", "qsv")
		if opts.HWDevice != "" {
			args = append(args, "-hwaccel_device", opts.HWDevice)
		}
	case "videotoolbox":
		args = append(args, "-hwaccel", "videotoolbox")
	}

	if curSec > 0 {
		args = append(args, "-ss", FormatTimestamp(curSec))
	}
	if stopSec > curSec {
		args = append(args, "-to", FormatTimestamp(stopSec))
	}
	args = append(args, "-i", currentPath)

	if isImageSub {
		fc := fmt.Sprintf("[0:v][0:%d]overlay", *opts.SubtitleBurnInIndex)
		if scale := buildScaleFilter(opts.MaxWidth, opts.MaxHeight, false); scale != "" {
			fc += "," + scale
		}
		if hw == "vaapi" {
			fc += ",format=nv12,hwupload"
		}
		fc += "[vout]"
		args = append(args, "-filter_complex", fc, "-map", "[vout]")
	} else {
		args = append(args, "-map", "0:v:0")
		var vfParts []string
		if hasTextSub {
			if opts.SubtitleBurnInPath != "" {
				vfParts = append(vfParts, "subtitles="+escapeFFmpegFilterPath(opts.SubtitleBurnInPath))
			} else if opts.SubtitleBurnInIndex != nil {
				subIdx := 0
				if opts.SubtitleBurnInSubIndex != nil {
					subIdx = *opts.SubtitleBurnInSubIndex
				} else {
					subIdx = resolveSubtitleStreamOrdinal(currentPath, *opts.SubtitleBurnInIndex)
				}
				vfParts = append(vfParts, fmt.Sprintf("subtitles=%s:si=%d", escapeFFmpegFilterPath(currentPath), subIdx))
			}
		}
		useVAAPIScale := hw == "vaapi" && !needsSWFilter
		if scale := buildScaleFilter(opts.MaxWidth, opts.MaxHeight, useVAAPIScale); scale != "" {
			vfParts = append(vfParts, scale)
		}
		if hw == "vaapi" && needsSWFilter {
			vfParts = append(vfParts, "format=nv12,hwupload")
		}
		if len(vfParts) > 0 {
			args = append(args, "-vf", strings.Join(vfParts, ","))
		}
	}

	if opts.AudioStreamIndex != nil {
		args = append(args, "-map", fmt.Sprintf("0:%d", *opts.AudioStreamIndex))
	} else {
		args = append(args, "-map", "0:a:0?")
	}

	hevc := isHEVCCodec(opts.VideoCodec)
	switch hw {
	case "vaapi":
		vcodec := "h264_vaapi"
		if hevc {
			vcodec = "hevc_vaapi"
		}
		args = append(args, "-c:v", vcodec)
	case "nvenc":
		vcodec := "h264_nvenc"
		if hevc {
			vcodec = "hevc_nvenc"
		}
		args = append(args, "-c:v", vcodec, "-preset", mapNvencPreset(preset))
	case "qsv":
		vcodec := "h264_qsv"
		if hevc {
			vcodec = "hevc_qsv"
		}
		args = append(args, "-c:v", vcodec, "-preset", preset)
	case "videotoolbox":
		vcodec := "h264_videotoolbox"
		if hevc {
			vcodec = "hevc_videotoolbox"
		}
		args = append(args, "-c:v", vcodec)
	default:
		vcodec := resolveSWVideoCodec(opts.VideoCodec)
		args = append(args, "-c:v", vcodec, "-preset", preset, "-pix_fmt", "yuv420p")
	}

	if opts.MaxBitrate > 0 {
		br := strconv.FormatInt(opts.MaxBitrate, 10)
		buf := strconv.FormatInt(opts.MaxBitrate*2, 10)
		args = append(args, "-b:v", br, "-maxrate", br, "-bufsize", buf)
	}

	acodec := opts.AudioCodec
	if acodec == "" {
		acodec = "aac"
	}
	args = append(args, "-c:a", acodec)
	if strings.EqualFold(acodec, "aac") {
		args = append(args, "-ac", "2")
	}

	args = append(args,
		"-force_key_frames", fmt.Sprintf("expr:gte(t,n_forced*%d.0000)", segDur),
		"-start_number", strconv.FormatInt(startNum, 10),
		"-hls_playlist_type", "vod",
		"-hls_time", strconv.Itoa(segDur),
		"-hls_list_size", "0",
		"-hls_segment_filename", segPattern,
		"-f", "hls",
		"-y", playlistPath,
	)
	return args
}

func buildScaleFilter(maxWidth, maxHeight int, isVAAPI bool) string {
	if maxWidth <= 0 && maxHeight <= 0 {
		return ""
	}
	if isVAAPI {
		switch {
		case maxWidth > 0 && maxHeight > 0:
			return fmt.Sprintf("scale_vaapi=w='min(%d,iw)':h='min(%d,ih)':force_original_aspect_ratio=decrease", maxWidth, maxHeight)
		case maxWidth > 0:
			return fmt.Sprintf("scale_vaapi=w='min(%d,iw)':h=-2", maxWidth)
		default:
			return fmt.Sprintf("scale_vaapi=w=-2:h='min(%d,ih)'", maxHeight)
		}
	}
	switch {
	case maxWidth > 0 && maxHeight > 0:
		return fmt.Sprintf("scale=w='min(%d,iw)':h='min(%d,ih)':force_original_aspect_ratio=decrease,scale=trunc(iw/2)*2:trunc(ih/2)*2", maxWidth, maxHeight)
	case maxWidth > 0:
		return fmt.Sprintf("scale=w='min(%d,iw)':h=-2,scale=trunc(iw/2)*2:trunc(ih/2)*2", maxWidth)
	default:
		return fmt.Sprintf("scale=w=-2:h='min(%d,ih)',scale=trunc(iw/2)*2:trunc(ih/2)*2", maxHeight)
	}
}

func escapeFFmpegFilterPath(p string) string {
	// Level 1: filter option value escaping (\, :, ', =)
	r1 := strings.NewReplacer(
		`\`, `\\`,
		`:`, `\:`,
		`'`, `\'`,
		`=`, `\=`,
	)
	s1 := r1.Replace(p)

	// Level 2: filtergraph description escaping (\, ', [, ], ,, ;)
	r2 := strings.NewReplacer(
		`\`, `\\`,
		`'`, `\'`,
		`[`, `\[`,
		`]`, `\]`,
		`,`, `\,`,
		`;`, `\;`,
	)
	return r2.Replace(s1)
}

func resolveSubtitleStreamOrdinal(path string, containerIndex int) int {
	if strings.TrimSpace(path) == "" {
		return 0
	}
	resp, err := FFprobe(path)
	if err != nil {
		return 0
	}
	subOrdinal := 0
	for _, st := range resp.Streams {
		if strings.EqualFold(st.CodecType, "subtitle") {
			if st.Index == containerIndex {
				return subOrdinal
			}
			subOrdinal++
		}
	}
	return 0
}

func isHEVCCodec(codec string) bool {
	c := strings.ToLower(strings.TrimSpace(codec))
	return c == "hevc" || c == "h265" || c == "libx265" || strings.HasPrefix(c, "hevc_")
}

func resolveSWVideoCodec(codec string) string {
	c := strings.ToLower(strings.TrimSpace(codec))
	switch c {
	case "", "h264", "avc":
		return "libx264"
	case "hevc", "h265":
		return "libx265"
	default:
		return codec
	}
}

func mapNvencPreset(preset string) string {
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case "ultrafast", "superfast", "veryfast", "faster", "fast":
		return "fast"
	case "medium":
		return "medium"
	case "slow", "slower", "veryslow":
		return "slow"
	default:
		return preset
	}
}

func (f *FfmpegSession) Start() {
	f.Stop()

	f.lock.Lock()
	if f.destroyed {
		f.lock.Unlock()
		return
	}
	tp := f.TranscodePath
	hwAccel := f.Options.HWAccel
	if hwAccel == "" {
		hwAccel = "none"
	}
	playMethod := f.Options.PlayMethod
	segDur := f.Options.SegmentDuration
	if segDur <= 0 {
		segDur = 2
	}
	firstSeg := f.CurrentPlaybackSecond / int64(segDur)
	f.LastAccessAt = time.Now().UTC()
	if tp != "" {
		if err := os.MkdirAll(tp, 0755); err != nil {
			f.lock.Unlock()
			log.Printf("[ERROR]: failed to create transcode path %s: %v\n", tp, err)
			return
		}
	}
	f.lock.Unlock()

	if playMethod == PlayMethodRemux || strings.EqualFold(hwAccel, "none") {
		_, _, _ = f.launchProcess("none")
		return
	}

	sessionCtx, doneCh, err := f.launchProcess(hwAccel)
	if err != nil {
		if f.isDestroyed() {
			return
		}
		f.lock.Lock()
		f.UsedSoftwareFallback = true
		f.lock.Unlock()
		_, _, _ = f.launchProcess("none")
		return
	}

	if f.waitForFirstSegmentOrExit(sessionCtx, firstSeg, doneCh, 5*time.Second) {
		return
	}

	if sessionCtx.Err() != nil || f.isDestroyed() {
		return
	}

	f.Stop()
	if f.isDestroyed() {
		return
	}
	f.lock.Lock()
	f.UsedSoftwareFallback = true
	f.lock.Unlock()
	_, _, _ = f.launchProcess("none")
}

func (f *FfmpegSession) launchProcess(hwAccel string) (context.Context, <-chan error, error) {
	args := f.BuildArgs(hwAccel)
	ctx, cancel := context.WithCancel(context.Background())
	proc := exec.CommandContext(ctx, "ffmpeg", args...)

	stderrPipe, err := proc.StderrPipe()
	if err != nil {
		log.Printf("[ERROR]: failed to create stderr pipe: %v\n", err)
	}

	f.lock.Lock()
	if f.destroyed {
		f.lock.Unlock()
		cancel()
		return nil, nil, errors.New("session destroyed")
	}
	f.lock.Unlock()

	if err := proc.Start(); err != nil {
		cancel()
		log.Printf("[ERROR]: ffmpeg process start error: %v\n", err)
		return nil, nil, err
	}

	doneCh := make(chan error, 1)
	waitDone := make(chan struct{})
	stderrDone := make(chan struct{})

	if stderrPipe != nil {
		go func() {
			defer close(stderrDone)
			f.trackStderr(stderrPipe)
		}()
	} else {
		close(stderrDone)
	}

	f.lock.Lock()
	if f.destroyed {
		f.lock.Unlock()
		cancel()
		if proc.Process != nil {
			_ = proc.Process.Kill()
		}
		<-stderrDone
		_ = proc.Wait()
		close(doneCh)
		close(waitDone)
		return nil, nil, errors.New("session destroyed")
	}
	f.Proc = proc
	f.runCtx = ctx
	f.runCancel = cancel
	f.waitDone = waitDone
	f.lock.Unlock()

	go func() {
		<-stderrDone
		waitErr := proc.Wait()
		doneCh <- waitErr
		close(doneCh)
		close(waitDone)
	}()

	return ctx, doneCh, nil
}

func (f *FfmpegSession) waitForFirstSegmentOrExit(ctx context.Context, firstSeg int64, doneCh <-chan error, timeout time.Duration) bool {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	for {
		if f.DoesSegmentExist(firstSeg) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case err, ok := <-doneCh:
			if !ok || err != nil {
				return f.DoesSegmentExist(firstSeg)
			}
			return f.DoesSegmentExist(firstSeg) || f.doesPlaylistExist()
		case <-deadline.C:
			return true
		case <-ticker.C:
		}
	}
}

func (f *FfmpegSession) Stop() {
	f.lock.Lock()
	cancel := f.runCancel
	proc := f.Proc
	waitDone := f.waitDone
	f.Proc = nil
	f.runCancel = nil
	f.runCtx = nil
	f.waitDone = nil
	f.lock.Unlock()

	if cancel != nil {
		cancel()
	}
	if proc != nil && proc.Process != nil {
		_ = proc.Process.Kill()
	}
	if waitDone != nil {
		select {
		case <-waitDone:
		case <-time.After(3 * time.Second):
		}
	}
}

func (f *FfmpegSession) Destroy() error {
	f.lock.Lock()
	f.destroyed = true
	transcodePath := f.TranscodePath
	f.lock.Unlock()

	f.Stop()
	if transcodePath != "" {
		return os.RemoveAll(transcodePath)
	}
	return nil
}

func (f *FfmpegSession) isDestroyed() bool {
	f.lock.Lock()
	d := f.destroyed
	f.lock.Unlock()
	return d
}

func (f *FfmpegSession) Touch() {
	f.lock.Lock()
	f.LastAccessAt = time.Now().UTC()
	f.lock.Unlock()
}

func (f *FfmpegSession) LastAccessed() time.Time {
	f.lock.Lock()
	t := f.LastAccessAt
	f.lock.Unlock()
	return t
}

func (f *FfmpegSession) doesPlaylistExist() bool {
	f.lock.Lock()
	tp := f.TranscodePath
	f.lock.Unlock()
	info, err := os.Stat(filepath.Join(tp, "master.m3u8"))
	return err == nil && !info.IsDir() && info.Size() > 0
}

func (f *FfmpegSession) DoesSegmentExist(segment int64) bool {
	f.lock.Lock()
	tp := f.TranscodePath
	f.lock.Unlock()
	path := filepath.Join(tp, fmt.Sprintf("master%d.ts", segment))
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() > 0
}

func (f *FfmpegSession) WaitForSegment(segment int64, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if f.DoesSegmentExist(segment) {
			return true
		}
		if f.isDestroyed() {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
	return f.DoesSegmentExist(segment)
}

func (f *FfmpegSession) SkipTo(segmentNo int64) error {
	if f.SegmentBuffer == nil {
		return errors.New("segment buffer not initialized")
	}

	if f.SegmentBuffer.Lock != nil {
		f.SegmentBuffer.Lock.Lock()
		defer f.SegmentBuffer.Lock.Unlock()
	}

	if f.DoesSegmentExist(segmentNo) {
		return nil
	}

	f.lock.Lock()
	lastSeg := f.LastSegment
	segDur := f.Options.SegmentDuration
	if segDur <= 0 {
		segDur = 2
	}
	f.lock.Unlock()

	if int(segmentNo) >= lastSeg && lastSeg+5 > int(segmentNo) {
		if f.WaitForSegment(segmentNo, 5*time.Second) {
			return nil
		}
	}

	if err := f.SegmentBuffer.AddNewSegment(segmentNo); err != nil {
		return err
	}

	segmentToSkipTo := f.SegmentBuffer.GetCurrentSegment(segmentNo)
	if segmentToSkipTo == nil {
		return errors.New("could not find segment range")
	}

	f.lock.Lock()
	f.CurrentPlaybackSecond = segmentToSkipTo.StartSegment * int64(segDur)
	f.StopPlaybackSecond = (segmentToSkipTo.EndSegment + 1) * int64(segDur)
	f.lock.Unlock()

	f.Start()

	if !f.WaitForSegment(segmentNo, 10*time.Second) {
		return fmt.Errorf("timeout waiting for segment %d", segmentNo)
	}

	return nil
}

func (f *FfmpegSession) trackStderr(r io.Reader) {
	re := regexp.MustCompile(`master([0-9]+)\.ts`)
	num := regexp.MustCompile(`[0-9]+`)
	scanner := bufio.NewScanner(r)

	for scanner.Scan() {
		lineStr := scanner.Text()
		if match := re.FindString(lineStr); match != "" {
			if segStr := num.FindString(match); segStr != "" {
				if segVal, parseErr := strconv.Atoi(segStr); parseErr == nil {
					f.lock.Lock()
					f.LastSegment = segVal
					f.lock.Unlock()
				}
			}
		}
	}
}

func (f *FfmpegSession) TrackSegmentList() {
	// Preserved for backwards compatibility with interface callers
}
