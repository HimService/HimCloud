package httpapi

import "testing"

func TestDetectVideoMIME(t *testing.T) {
	cases := []struct {
		name     string
		rawMIME  string
		wantMIME string
		wantOK   bool
	}{
		{name: "clip.mp4", rawMIME: "", wantMIME: "video/mp4", wantOK: true},
		{name: "MOVIE.MOV", rawMIME: "application/octet-stream", wantMIME: "video/quicktime", wantOK: true},
		{name: "demo.webm", rawMIME: "video/webm", wantMIME: "video/webm", wantOK: true},
		{name: "archive.mkv", rawMIME: "", wantMIME: "video/x-matroska", wantOK: true},
		{name: "stream", rawMIME: "video/mp4; codecs=avc1", wantMIME: "video/mp4", wantOK: true},
		{name: "photo.jpg", rawMIME: "image/jpeg", wantMIME: "", wantOK: false},
		{name: "readme.md", rawMIME: "text/plain", wantMIME: "", wantOK: false},
	}

	for _, tc := range cases {
		gotMIME, gotOK := detectVideoMIME(tc.name, tc.rawMIME)
		if gotOK != tc.wantOK || gotMIME != tc.wantMIME {
			t.Errorf("detectVideoMIME(%q, %q) = (%q, %v), want (%q, %v)",
				tc.name, tc.rawMIME, gotMIME, gotOK, tc.wantMIME, tc.wantOK)
		}
	}
}
