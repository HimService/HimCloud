package service

import (
	"archive/zip"
	"bytes"
	"net/http/httptest"
	"testing"
)

func TestSingleZipEntry(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, err := z.Create("nested/example.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Write([]byte("sample")); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	for _, idx := range []string{"0", "1", "-1", "500", "x"} {
		r := httptest.NewRecorder()
		serveZipEntry(r, bytes.NewReader(b.Bytes()), int64(b.Len()), idx)
		if idx == "0" {
			if r.Code != 200 || r.Body.String() != "sample" || r.Header().Get("Content-Disposition") != "attachment; filename=example.txt" {
				t.Fatal(r.Code, r.Body.String(), r.Header())
			}
		} else if r.Code != 400 {
			t.Fatalf("unexpected response %d", r.Code)
		}
	}
}
