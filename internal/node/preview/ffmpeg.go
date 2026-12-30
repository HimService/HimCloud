package preview

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// FFmpegPlugin 封裝可選的外部 FFmpeg 執行檔呼叫（零 CGO，未啟用或系統未安裝時不影響啟動）。
type FFmpegPlugin struct {
	Enabled    bool
	BinaryPath string
	Timeout    time.Duration
}

func resolveSafeFFmpegBinary(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "ffmpeg":
		return "ffmpeg", nil
	case "ffmpeg.exe":
		return "ffmpeg.exe", nil
	default:
		return "", errors.New("基於安全原則，FFmpeg 執行檔僅允許系統 PATH 中的 ffmpeg 或 ffmpeg.exe")
	}
}

// Available 檢查 FFmpeg 外掛是否已啟用且系統可找到對應執行檔。
func (p FFmpegPlugin) Available() bool {
	if !p.Enabled {
		return false
	}
	bin, err := resolveSafeFFmpegBinary(p.BinaryPath)
	if err != nil {
		return false
	}
	_, err = exec.LookPath(bin)
	return err == nil
}

// EnsureVideoThumbnail 擷取影片第 1 秒作為 JPEG 封面縮圖並快取於 previewDir/{objectID}_vid.jpg。
func (p FFmpegPlugin) EnsureVideoThumbnail(ctx context.Context, objectPath, previewDir, objectID string, maxWidth int) (string, error) {
	if !p.Enabled {
		return "", errors.New("FFmpeg 影片縮圖外掛尚未啟用")
	}
	bin, err := resolveSafeFFmpegBinary(p.BinaryPath)
	if err != nil {
		return "", err
	}
	cleanID := filepath.Base(objectID)
	if cleanID == "" || cleanID == "." || cleanID == ".." {
		return "", errors.New("無效的物件識別碼")
	}
	thumbPath := filepath.Join(previewDir, cleanID+"_vid.jpg")
	if _, err := os.Stat(thumbPath); err == nil {
		return thumbPath, nil
	}
	if err := os.MkdirAll(previewDir, 0o755); err != nil {
		return "", err
	}
	if maxWidth <= 0 {
		maxWidth = 480
	}
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	tmpFile, err := os.CreateTemp(previewDir, cleanID+"_vid-*.jpg")
	if err != nil {
		return "", err
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()

	vf := fmt.Sprintf("scale='min(%d,iw)':-2", maxWidth)
	// 先嘗試擷取第 1 秒畫面避開片頭全黑；若影片過短失敗則退回第 0 秒首幀
	if err := runFFmpegFrame(runCtx, bin, "00:00:01", objectPath, vf, tmpPath); err != nil {
		if fallbackErr := runFFmpegFrame(runCtx, bin, "00:00:00", objectPath, vf, tmpPath); fallbackErr != nil {
			_ = os.Remove(tmpPath)
			return "", fmt.Errorf("FFmpeg 產生影片縮圖失敗: %w", fallbackErr)
		}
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

// runFFmpegFrame 呼叫外部 FFmpeg 擷取指定時間點的單一 JPEG 影格並確認輸出非空。
func runFFmpegFrame(ctx context.Context, bin, seekPos, objectPath, vf, outputPath string) error {
	cmd := exec.CommandContext(ctx, bin,
		"-y",
		"-ss", seekPos,
		"-i", objectPath,
		"-frames:v", "1",
		"-vf", vf,
		"-q:v", "4",
		"-f", "image2",
		outputPath,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w (%s)", err, string(out))
	}
	info, err := os.Stat(outputPath)
	if err != nil || info.Size() == 0 {
		return errors.New("FFmpeg 未產出有效影格")
	}
	return nil
}
