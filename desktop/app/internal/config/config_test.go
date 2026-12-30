package config

import "testing"

func TestNormalizeAndValidateServerURL(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{name: "遠端HTTPS合法", input: "https://drive.example.com/", want: "https://drive.example.com", wantErr: false},
		{name: "本機HTTP合法", input: "http://127.0.0.1:8080", want: "http://127.0.0.1:8080", wantErr: false},
		{name: "localhost合法", input: "http://localhost:8080/", want: "http://localhost:8080", wantErr: false},
		{name: "遠端HTTP禁止", input: "http://drive.example.com", wantErr: true},
		{name: "包含子路徑禁止", input: "https://drive.example.com/drives", wantErr: true},
		{name: "包含查詢參數禁止", input: "https://drive.example.com/?a=1", wantErr: true},
		{name: "不支援file協定", input: "file:///C:/test", wantErr: true},
		{name: "空字串禁止", input: "   ", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeAndValidateServerURL(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("預期錯誤但成功回傳 %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("預期成功但回傳錯誤: %v", err)
			}
			if got != tc.want {
				t.Fatalf("期望 %q，實際 %q", tc.want, got)
			}
		})
	}
}
