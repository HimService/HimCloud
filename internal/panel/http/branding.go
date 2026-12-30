package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"
)

type branding struct {
	Name       string `json:"name"`
	Color      string `json:"color"`
	Welcome    string `json:"welcome"`
	Footer     string `json:"footer"`
	Theme      string `json:"theme"`
	Logo       string `json:"logo"`
	Icon       string `json:"icon"`
	Background string `json:"background"`
}

func (s *Server) brandName(r *http.Request) string {
	if name, ok, _ := s.store.GetSetting(r.Context(), "site_name"); ok && name != "" {
		return name
	}
	return s.cfg.App.Name
}

func (s *Server) getBranding(w http.ResponseWriter, r *http.Request) {
	b := branding{Color: "#2563eb", Theme: "light", Welcome: "登入您的雲端硬碟"}
	raw, ok, err := s.store.GetSetting(r.Context(), "branding")
	if err != nil || (ok && json.Unmarshal([]byte(raw), &b) != nil) {
		writeError(w, 500, "無法讀取品牌設定")
		return
	}
	b.Name = s.brandName(r)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, b)
}

func validImage(data string, limit, edge int) bool {
	if data == "" {
		return true
	}
	prefix, body, found := strings.Cut(data, ",")
	if !found || len(body) > base64.StdEncoding.EncodedLen(limit) {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(body)
	if err != nil || len(raw) > limit {
		return false
	}
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (kind != "png" && kind != "jpeg") || prefix != "data:image/"+kind+";base64" || cfg.Width > edge || cfg.Height > edge {
		return false
	}
	_, _, err = image.Decode(bytes.NewReader(raw))
	return err == nil
}

var brandColor = regexp.MustCompile("^#[0-9a-fA-F]{6}$")

func (s *Server) saveBranding(w http.ResponseWriter, r *http.Request) {
	var b branding
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil || json.Unmarshal(raw, &b) != nil {
		writeError(w, 400, "設定格式或大小不符")
		return
	}
	b.Name = strings.TrimSpace(b.Name)
	if b.Name == "" || utf8.RuneCountInString(b.Name) > 48 || utf8.RuneCountInString(b.Welcome) > 100 || utf8.RuneCountInString(b.Footer) > 150 || !brandColor.MatchString(b.Color) || (b.Theme != "light" && b.Theme != "dark" && b.Theme != "system") {
		writeError(w, 400, "請檢查名稱、文字長度及主題")
		return
	}
	if !validImage(b.Logo, 256<<10, 1024) || !validImage(b.Icon, 64<<10, 256) || !validImage(b.Background, 2<<20, 4096) {
		writeError(w, 400, "圖片格式、尺寸或容量不符")
		return
	}
	encoded, _ := json.Marshal(b)
	if err := s.store.SaveBranding(r.Context(), b.Name, string(encoded)); err != nil {
		writeError(w, 500, "無法儲存品牌設定")
		return
	}
	writeJSON(w, 200, b)
}
