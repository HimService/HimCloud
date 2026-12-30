package preview

import (
	"archive/zip"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
)

// ZipEntry 描述壓縮檔內的單一項目（透過 ReadAt 讀取 Central Directory，無須解壓整檔）。
type ZipEntry struct {
	Name             string `json:"name"`
	IsDir            bool   `json:"is_dir"`
	UncompressedSize uint64 `json:"uncompressed_size"`
	CompressedSize   uint64 `json:"compressed_size"`
	ModifiedAt       string `json:"modified_at"`
}

// ListZipEntries 直接從磁碟物件讀取 ZIP 目錄，最多回傳 maxEntries 筆防止 ZIP Bomb 撐爆回應。
func ListZipEntries(objectPath string, maxEntries int) ([]ZipEntry, error) {
	if maxEntries <= 0 {
		maxEntries = 500
	}
	f, err := os.Open(objectPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(f, info.Size())
	if err != nil {
		return nil, fmt.Errorf("無效的 ZIP 檔案格式: %w", err)
	}

	limit := len(zr.File)
	if limit > maxEntries {
		limit = maxEntries
	}
	entries := make([]ZipEntry, 0, limit)
	for i := 0; i < limit; i++ {
		zf := zr.File[i]
		entries = append(entries, ZipEntry{
			Name:             zf.Name,
			IsDir:            zf.FileInfo().IsDir(),
			UncompressedSize: zf.UncompressedSize64,
			CompressedSize:   zf.CompressedSize64,
			ModifiedAt:       zf.Modified.UTC().Format("2006-01-02T15:04:05Z"),
		})
	}
	return entries, nil
}

const (
	maxThumbnailSourceBytes = 50 << 20   // 50 MiB 原始圖檔上限
	maxThumbnailDimension   = 16384      // 單邊最大像素上限
	maxThumbnailPixels      = 64_000_000 // 總像素上限（64 MP），防範圖片解壓縮炸彈 OOM
)

// EnsureImageThumbnail 產生並快取 JPEG 縮圖於 storage/previews/{objectID}.jpg（純 Go，零 CGO）。
func EnsureImageThumbnail(objectPath, previewDir, objectID string, maxWidth int) (string, error) {
	if maxWidth <= 0 {
		maxWidth = 320
	}
	cleanID := filepath.Base(objectID)
	if cleanID == "" || cleanID == "." || cleanID == ".." {
		return "", fmt.Errorf("無效的物件識別碼")
	}
	thumbPath := filepath.Join(previewDir, cleanID+".jpg")
	if _, err := os.Stat(thumbPath); err == nil {
		return thumbPath, nil
	}

	srcFile, err := os.Open(objectPath)
	if err != nil {
		return "", err
	}
	defer srcFile.Close()

	info, err := srcFile.Stat()
	if err != nil {
		return "", err
	}
	if info.Size() > maxThumbnailSourceBytes {
		return "", fmt.Errorf("圖片檔案超過縮圖處理上限")
	}

	// 先以 DecodeConfig 檢查圖片尺寸，防止極小壓縮檔解壓成數 GB 像素造成 OOM
	cfg, _, err := image.DecodeConfig(srcFile)
	if err != nil {
		return "", fmt.Errorf("不支援的圖片格式: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxThumbnailDimension || cfg.Height > maxThumbnailDimension || int64(cfg.Width)*int64(cfg.Height) > maxThumbnailPixels {
		return "", fmt.Errorf("圖片解析度超出縮圖安全上限")
	}
	if _, err := srcFile.Seek(0, 0); err != nil {
		return "", err
	}

	img, _, err := image.Decode(srcFile)
	if err != nil {
		return "", fmt.Errorf("不支援的圖片格式: %w", err)
	}

	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	var dst image.Image = img
	if w > maxWidth && w > 0 && h > 0 {
		newW := maxWidth
		newH := int(float64(h) * (float64(maxWidth) / float64(w)))
		if newH < 1 {
			newH = 1
		}
		resized := image.NewRGBA(image.Rect(0, 0, newW, newH))
		for y := 0; y < newH; y++ {
			srcY := bounds.Min.Y + y*h/newH
			for x := 0; x < newW; x++ {
				srcX := bounds.Min.X + x*w/newW
				resized.Set(x, y, img.At(srcX, srcY))
			}
		}
		dst = resized
	}

	if err := os.MkdirAll(previewDir, 0o755); err != nil {
		return "", err
	}
	// 先寫入同目錄暫存檔再原子更名，避免併發請求造成縮圖截斷或損毀
	tmpFile, err := os.CreateTemp(previewDir, cleanID+"-*.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := tmpFile.Name()
	if err := jpeg.Encode(tmpFile, dst, &jpeg.Options{Quality: 80}); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := os.Rename(tmpPath, thumbPath); err != nil {
		_ = os.Remove(tmpPath)
		if _, statErr := os.Stat(thumbPath); statErr == nil {
			return thumbPath, nil
		}
		return "", err
	}
	return thumbPath, nil
}
