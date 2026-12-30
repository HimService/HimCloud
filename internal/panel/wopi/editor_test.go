package wopi

import (
	"net/url"
	"strings"
	"testing"
)

func TestOfficeDiscovery(t *testing.T) {
	xml := `<wopi-discovery><net-zone><app><action name="edit" ext="docx" urlsrc="https://office.example/editor?lang=zh&amp;&lt;ui=UI_LLCC&amp;&gt;"/></app></net-zone></wopi-discovery>`
	source := "https://panel.example/wopi/files/abc"
	action, e := editorURL(strings.NewReader(xml), "https://office.example", "DOCX", source)
	if e != nil {
		t.Fatal(e)
	}
	u, e := url.Parse(action)
	if e != nil || u.Query().Get("WOPISrc") != source || u.Query().Get("lang") != "zh" {
		t.Fatal(action)
	}
	if _, e = editorURL(strings.NewReader(xml), "https://other.example", "docx", source); e == nil {
		t.Fatal("foreign editor accepted")
	}
}
