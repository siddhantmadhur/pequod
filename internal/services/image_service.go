package services

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
	"github.com/siddhantmadhur/pequod/pkg/transcoder"
)

const maxRemoteImageBytes = 32 << 20 // 32 MiB

type ImageService interface {
	CacheRemoteArtwork(ctx context.Context, itemID int64, artworkType, sourceURL string) (*domain.Artwork, error)
	IndexLocalArtwork(ctx context.Context, itemID int64, artworkType, localPath string) (*domain.Artwork, error)
	GenerateVideoThumbnail(ctx context.Context, itemID int64, videoPath string) (*domain.Artwork, error)
	GetImage(ctx context.Context, itemID int64, artworkType string, maxWidth, maxHeight, quality int) ([]byte, string, string, error)
	GetPrimaryArtworkTag(ctx context.Context, itemID int64) string
}

type imageService struct {
	artworkRepo repository.ArtworkRepository
	cacheDir    string
	httpClient  *http.Client
}

func NewImageService(artworkRepo repository.ArtworkRepository, cacheDir string) ImageService {
	return &imageService{
		artworkRepo: artworkRepo,
		cacheDir:    cacheDir,
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

func (s *imageService) imagesDir() string {
	base := s.cacheDir
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "images")
}

func (s *imageService) CacheRemoteArtwork(ctx context.Context, itemID int64, artworkType, sourceURL string) (*domain.Artwork, error) {
	if itemID <= 0 || strings.TrimSpace(artworkType) == "" || strings.TrimSpace(sourceURL) == "" {
		return nil, domain.ErrInvalidInput
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sourceURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create image request: %w", err)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download image: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download image: unexpected status %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxRemoteImageBytes))
	if err != nil {
		return nil, fmt.Errorf("read image body: %w", err)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("download image: empty response")
	}

	tag := hashTag(data)
	width, height, format := probeImageBytes(data)
	ext := resolveImageExt(format, resp.Header.Get("Content-Type"), sourceURL)

	imgDir := s.imagesDir()
	if err := os.MkdirAll(imgDir, 0755); err != nil {
		return nil, fmt.Errorf("create image cache dir: %w", err)
	}

	destPath := filepath.Join(imgDir, fmt.Sprintf("%d_%s_%s%s", itemID, sanitizePathToken(artworkType), tag, ext))
	if err := os.WriteFile(destPath, data, 0644); err != nil {
		return nil, fmt.Errorf("write cached image: %w", err)
	}

	return s.artworkRepo.Upsert(ctx, &domain.Artwork{
		ItemID:      itemID,
		ArtworkType: artworkType,
		SourceURL:   sourceURL,
		LocalPath:   destPath,
		Width:       width,
		Height:      height,
		Tag:         tag,
	})
}

func (s *imageService) IndexLocalArtwork(ctx context.Context, itemID int64, artworkType, localPath string) (*domain.Artwork, error) {
	if itemID <= 0 || strings.TrimSpace(artworkType) == "" || strings.TrimSpace(localPath) == "" {
		return nil, domain.ErrInvalidInput
	}

	data, err := os.ReadFile(localPath)
	if err != nil {
		return nil, fmt.Errorf("read local artwork: %w", err)
	}
	if len(data) == 0 {
		return nil, domain.ErrInvalidInput
	}

	tag := hashTag(data)
	width, height, _ := probeImageBytes(data)

	return s.artworkRepo.Upsert(ctx, &domain.Artwork{
		ItemID:      itemID,
		ArtworkType: artworkType,
		LocalPath:   localPath,
		Width:       width,
		Height:      height,
		Tag:         tag,
	})
}

func (s *imageService) GenerateVideoThumbnail(ctx context.Context, itemID int64, videoPath string) (*domain.Artwork, error) {
	if itemID <= 0 || strings.TrimSpace(videoPath) == "" {
		return nil, domain.ErrInvalidInput
	}

	imgDir := s.imagesDir()
	if err := os.MkdirAll(imgDir, 0755); err != nil {
		return nil, fmt.Errorf("create image cache dir: %w", err)
	}

	outPath := filepath.Join(imgDir, fmt.Sprintf("%d_thumb.jpg", itemID))
	if err := transcoder.ExtractThumbnail(videoPath, outPath, 0); err != nil {
		return nil, err
	}

	data, err := os.ReadFile(outPath)
	if err != nil {
		return nil, fmt.Errorf("read generated thumbnail: %w", err)
	}

	tag := hashTag(data)
	width, height, _ := probeImageBytes(data)

	return s.artworkRepo.Upsert(ctx, &domain.Artwork{
		ItemID:      itemID,
		ArtworkType: domain.ArtworkTypeThumb,
		LocalPath:   outPath,
		Width:       width,
		Height:      height,
		Tag:         tag,
	})
}

func (s *imageService) GetImage(ctx context.Context, itemID int64, artworkType string, maxWidth, maxHeight, quality int) ([]byte, string, string, error) {
	if itemID <= 0 || strings.TrimSpace(artworkType) == "" {
		return nil, "", "", domain.ErrInvalidInput
	}

	art, err := s.artworkRepo.GetByItemAndType(ctx, itemID, artworkType)
	if err != nil {
		// Fall back from primary -> thumb so items with only generated thumbnails or episode stills still render.
		if errors.Is(err, domain.ErrNotFound) && artworkType == domain.ArtworkTypePrimary {
			art, err = s.artworkRepo.GetByItemAndType(ctx, itemID, domain.ArtworkTypeThumb)
		}
		if err != nil {
			return nil, "", "", err
		}
	}

	if art.LocalPath == "" && art.SourceURL != "" {
		cached, cacheErr := s.CacheRemoteArtwork(ctx, itemID, art.ArtworkType, art.SourceURL)
		if cacheErr == nil && cached != nil {
			art = cached
		}
	}
	if art.LocalPath == "" {
		return nil, "", "", domain.ErrNotFound
	}

	if maxWidth <= 0 && maxHeight <= 0 {
		data, err := os.ReadFile(art.LocalPath)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, "", "", domain.ErrNotFound
			}
			return nil, "", "", err
		}
		_, _, format := probeImageBytes(data)
		ct := contentTypeForFormat(format, art.LocalPath)
		etag := art.Tag
		if etag == "" {
			etag = hashTag(data)
		}
		return data, ct, etag, nil
	}

	if quality <= 0 || quality > 100 {
		quality = 85
	}

	variantDir := filepath.Join(s.imagesDir(), "variants")
	variantKey := fmt.Sprintf("%d_%s_%s_w%d_h%d_q%d", itemID, sanitizePathToken(art.ArtworkType), art.Tag, maxWidth, maxHeight, quality)
	// Check cached JPEG or PNG variant on disk.
	for _, candidate := range []struct {
		ext string
		ct  string
	}{
		{".jpg", "image/jpeg"},
		{".png", "image/png"},
	} {
		vp := filepath.Join(variantDir, variantKey+candidate.ext)
		if cachedBytes, readErr := os.ReadFile(vp); readErr == nil && len(cachedBytes) > 0 {
			return cachedBytes, candidate.ct, variantKey, nil
		}
	}

	origData, err := os.ReadFile(art.LocalPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, "", "", domain.ErrNotFound
		}
		return nil, "", "", err
	}

	srcImg, format, err := image.Decode(bytes.NewReader(origData))
	if err != nil {
		return nil, "", "", fmt.Errorf("decode image: %w", err)
	}

	bounds := srcImg.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil, "", "", fmt.Errorf("invalid image dimensions %dx%d", srcW, srcH)
	}

	dstW, dstH := fitDimensions(srcW, srcH, maxWidth, maxHeight)
	var outImg image.Image = srcImg
	if dstW != srcW || dstH != srcH {
		dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
		draw.CatmullRom.Scale(dst, dst.Bounds(), srcImg, bounds, draw.Over, nil)
		outImg = dst
	}

	var buf bytes.Buffer
	outExt := ".jpg"
	outCT := "image/jpeg"
	if strings.EqualFold(format, "png") && quality >= 95 {
		outExt = ".png"
		outCT = "image/png"
		if err := png.Encode(&buf, outImg); err != nil {
			return nil, "", "", fmt.Errorf("encode png: %w", err)
		}
	} else {
		if err := jpeg.Encode(&buf, outImg, &jpeg.Options{Quality: quality}); err != nil {
			return nil, "", "", fmt.Errorf("encode jpeg: %w", err)
		}
	}

	outBytes := buf.Bytes()
	if mkErr := os.MkdirAll(variantDir, 0755); mkErr == nil {
		_ = os.WriteFile(filepath.Join(variantDir, variantKey+outExt), outBytes, 0644)
	}

	return outBytes, outCT, variantKey, nil
}

func (s *imageService) GetPrimaryArtworkTag(ctx context.Context, itemID int64) string {
	if itemID <= 0 {
		return ""
	}
	art, err := s.artworkRepo.GetByItemAndType(ctx, itemID, domain.ArtworkTypePrimary)
	if err == nil && art != nil {
		return art.Tag
	}
	art, err = s.artworkRepo.GetByItemAndType(ctx, itemID, domain.ArtworkTypeThumb)
	if err == nil && art != nil {
		return art.Tag
	}
	return ""
}

func fitDimensions(srcW, srcH, maxWidth, maxHeight int) (int, int) {
	dstW, dstH := srcW, srcH
	if maxWidth > 0 && dstW > maxWidth {
		dstH = int(math.Round(float64(dstH) * float64(maxWidth) / float64(dstW)))
		dstW = maxWidth
	}
	if maxHeight > 0 && dstH > maxHeight {
		dstW = int(math.Round(float64(dstW) * float64(maxHeight) / float64(dstH)))
		dstH = maxHeight
	}
	if dstW < 1 {
		dstW = 1
	}
	if dstH < 1 {
		dstH = 1
	}
	return dstW, dstH
}

func hashTag(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

func probeImageBytes(data []byte) (int, int, string) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, ""
	}
	return cfg.Width, cfg.Height, format
}

func resolveImageExt(format, contentType, rawURL string) string {
	switch strings.ToLower(format) {
	case "jpeg", "jpg":
		return ".jpg"
	case "png":
		return ".png"
	case "webp":
		return ".webp"
	case "gif":
		return ".gif"
	}

	if ct := strings.TrimSpace(strings.Split(contentType, ";")[0]); ct != "" {
		if exts, err := mime.ExtensionsByType(ct); err == nil && len(exts) > 0 {
			return exts[0]
		}
	}

	if u, err := url.Parse(rawURL); err == nil {
		if ext := strings.ToLower(filepath.Ext(u.Path)); ext != "" && len(ext) <= 5 {
			return ext
		}
	}
	return ".jpg"
}

func contentTypeForFormat(format, filePath string) string {
	switch strings.ToLower(format) {
	case "jpeg", "jpg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "webp":
		return "image/webp"
	case "gif":
		return "image/gif"
	}
	switch strings.ToLower(filepath.Ext(filePath)) {
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	default:
		return "image/jpeg"
	}
}

func sanitizePathToken(s string) string {
	r := strings.NewReplacer("/", "_", "\\", "_", "..", "_", " ", "_")
	return r.Replace(strings.ToLower(strings.TrimSpace(s)))
}
