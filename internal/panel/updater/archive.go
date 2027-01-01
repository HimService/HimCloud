package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ExtractReleaseArchive 安全解壓縮 .tar.gz 或 .zip 更新包至 destDir，
// 會自動剝離單層頂層資料夾（例如 mycloud-linux-amd64/）、防範路徑穿越與解壓炸彈，
// 並驗證執行檔與前端 web/dist/index.html 皆完整存在。
func ExtractReleaseArchive(archivePath, destDir, targetOS string) (string, error) {
	if targetOS == "" {
		targetOS = runtime.GOOS
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", fmt.Errorf("建立解壓目錄失敗: %w", err)
	}

	lower := strings.ToLower(archivePath)
	var err error
	switch {
	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz"):
		err = extractTarGz(archivePath, destDir)
	case strings.HasSuffix(lower, ".zip"):
		err = extractZip(archivePath, destDir)
	default:
		return "", errors.New("不支援的更新壓縮包格式（僅支援 .tar.gz 與 .zip）")
	}
	if err != nil {
		return "", err
	}

	binName := "mycloud"
	if targetOS == "windows" {
		binName = "mycloud.exe"
	}
	binPath := filepath.Join(destDir, binName)
	binInfo, err := os.Stat(binPath)
	if err != nil || binInfo.IsDir() || binInfo.Size() == 0 {
		return "", fmt.Errorf("更新包缺少必要執行檔 %s", binName)
	}
	if targetOS != "windows" {
		if err := os.Chmod(binPath, 0o755); err != nil {
			return "", fmt.Errorf("設定執行檔權限失敗: %w", err)
		}
	}

	webIndex := filepath.Join(destDir, "web", "dist", "index.html")
	if info, statErr := os.Stat(webIndex); statErr != nil || info.IsDir() || info.Size() == 0 {
		return "", errors.New("更新包缺少必要前端資源 web/dist/index.html")
	}

	return binPath, nil
}

// stripArchiveTopDir 若路徑位於 mycloud-<os>-<arch>/ 頂層資料夾下則剝離第一層，方便統一落地結構。
func stripArchiveTopDir(name string) string {
	cleaned := strings.TrimPrefix(strings.ReplaceAll(name, "\\", "/"), "./")
	cleaned = strings.TrimPrefix(cleaned, "/")
	if cleaned == "" {
		return ""
	}
	parts := strings.SplitN(cleaned, "/", 2)
	if len(parts) == 2 && strings.HasPrefix(strings.ToLower(parts[0]), "mycloud-") {
		return parts[1]
	}
	return cleaned
}

func safeJoinDest(destDir, relPath string) (string, error) {
	if relPath == "" {
		return "", nil
	}
	cleanDest := filepath.Clean(destDir)
	target := filepath.Join(cleanDest, filepath.FromSlash(relPath))
	cleanTarget := filepath.Clean(target)
	prefix := cleanDest + string(os.PathSeparator)
	if cleanTarget != cleanDest && !strings.HasPrefix(cleanTarget, prefix) {
		return "", fmt.Errorf("偵測到非法路徑穿越項目: %s", relPath)
	}
	return cleanTarget, nil
}

func extractTarGz(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("開啟壓縮包失敗: %w", err)
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("解析 gzip 串流失敗: %w", err)
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	var totalWritten int64
	maxTotal := int64(MaxArchiveBytes) * 2

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("讀取 tar 內容失敗: %w", err)
		}

		rel := stripArchiveTopDir(hdr.Name)
		if rel == "" {
			continue
		}
		target, err := safeJoinDest(destDir, rel)
		if err != nil {
			return err
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("建立目錄失敗: %w", err)
			}
		case tar.TypeReg:
			if hdr.Size < 0 || hdr.Size > MaxExtractedFileBytes {
				return fmt.Errorf("更新包檔案 %s 超過大小上限", rel)
			}
			totalWritten += hdr.Size
			if totalWritten > maxTotal {
				return errors.New("更新包解壓總大小超過安全上限")
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return fmt.Errorf("建立父目錄失敗: %w", err)
			}
			mode := os.FileMode(0o644)
			if hdr.Mode&0o111 != 0 {
				mode = 0o755
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return fmt.Errorf("寫入檔案失敗: %w", err)
			}
			written, copyErr := io.Copy(out, io.LimitReader(tr, MaxExtractedFileBytes+1))
			closeErr := out.Close()
			if copyErr != nil {
				return fmt.Errorf("解壓檔案失敗: %w", copyErr)
			}
			if closeErr != nil {
				return fmt.Errorf("關閉檔案失敗: %w", closeErr)
			}
			if written > MaxExtractedFileBytes {
				return fmt.Errorf("更新包檔案 %s 實際大小超過上限", rel)
			}
		default:
			// 忽略符號連結、裝置檔等非一般檔案項目以防止逃逸攻擊
			continue
		}
	}
	return nil
}

func extractZip(archivePath, destDir string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("開啟 zip 壓縮包失敗: %w", err)
	}
	defer zr.Close()

	var totalWritten int64
	maxTotal := int64(MaxArchiveBytes) * 2

	for _, f := range zr.File {
		rel := stripArchiveTopDir(f.Name)
		if rel == "" {
			continue
		}
		target, err := safeJoinDest(destDir, rel)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("建立目錄失敗: %w", err)
			}
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("建立父目錄失敗: %w", err)
		}

		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("讀取 zip 項目失敗: %w", err)
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			rc.Close()
			return fmt.Errorf("建立檔案失敗: %w", err)
		}
		written, copyErr := io.Copy(out, io.LimitReader(rc, MaxExtractedFileBytes+1))
		closeOutErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return fmt.Errorf("解壓 zip 檔案失敗: %w", copyErr)
		}
		if closeOutErr != nil {
			return fmt.Errorf("關閉檔案失敗: %w", closeOutErr)
		}
		if written > MaxExtractedFileBytes {
			return fmt.Errorf("更新包檔案 %s 超過大小上限", rel)
		}
		totalWritten += written
		if totalWritten > maxTotal {
			return errors.New("更新包解壓總大小超過安全上限")
		}
	}
	return nil
}
