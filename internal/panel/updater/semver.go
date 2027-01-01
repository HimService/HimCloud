package updater

import (
	"fmt"
	"strconv"
	"strings"
)

// NormalizeVersion 去除版本字串前綴 v/V 與空白，便於統一顯示與比對。
func NormalizeVersion(v string) string {
	return strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(v), "v"), "V")
}

type parsedSemver struct {
	major      int
	minor      int
	patch      int
	prerelease string
	valid      bool
}

func parseSemver(raw string) parsedSemver {
	s := NormalizeVersion(raw)
	if s == "" {
		return parsedSemver{}
	}
	// 忽略 build metadata (+xxx)
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	var pre string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return parsedSemver{}
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	patch := 0
	var err3 error
	if len(parts) == 3 {
		patch, err3 = strconv.Atoi(parts[2])
	}
	if err1 != nil || err2 != nil || err3 != nil || major < 0 || minor < 0 || patch < 0 {
		return parsedSemver{}
	}
	return parsedSemver{
		major:      major,
		minor:      minor,
		patch:      patch,
		prerelease: pre,
		valid:      true,
	}
}

// CompareSemver 比較兩個語意化版本：a > b 回傳 1、a == b 回傳 0、a < b 回傳 -1。
// 遵循 SemVer 2.0：相同主次修訂號時，正式版大於預發行版（例如 2.0.0 > 2.0.0-rc.1）。
func CompareSemver(a, b string) int {
	pa := parseSemver(a)
	pb := parseSemver(b)
	if !pa.valid || !pb.valid {
		na := NormalizeVersion(a)
		nb := NormalizeVersion(b)
		if na == nb {
			return 0
		}
		if na > nb {
			return 1
		}
		return -1
	}
	if pa.major != pb.major {
		if pa.major > pb.major {
			return 1
		}
		return -1
	}
	if pa.minor != pb.minor {
		if pa.minor > pb.minor {
			return 1
		}
		return -1
	}
	if pa.patch != pb.patch {
		if pa.patch > pb.patch {
			return 1
		}
		return -1
	}
	if pa.prerelease == pb.prerelease {
		return 0
	}
	if pa.prerelease == "" {
		return 1
	}
	if pb.prerelease == "" {
		return -1
	}
	return comparePrerelease(pa.prerelease, pb.prerelease)
}

func comparePrerelease(a, b string) int {
	pa := strings.Split(a, ".")
	pb := strings.Split(b, ".")
	n := len(pa)
	if len(pb) < n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		if pa[i] == pb[i] {
			continue
		}
		na, errA := strconv.Atoi(pa[i])
		nb, errB := strconv.Atoi(pb[i])
		switch {
		case errA == nil && errB == nil:
			if na > nb {
				return 1
			}
			return -1
		case errA == nil:
			return -1
		case errB == nil:
			return 1
		default:
			if pa[i] > pb[i] {
				return 1
			}
			return -1
		}
	}
	if len(pa) > len(pb) {
		return 1
	}
	if len(pa) < len(pb) {
		return -1
	}
	return 0
}

// ExpectedAssetName 依據作業系統與 CPU 架構回傳 GitHub Release 對應壓縮包檔名。
func ExpectedAssetName(goos, goarch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("mycloud-%s-%s%s", goos, goarch, ext)
}
