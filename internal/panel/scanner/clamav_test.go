package scanner_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"testing"

	"github.com/mycloud/mycloud/internal/panel/scanner"
)

func startMockClamd(t *testing.T, reply string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("啟動模擬 clamd 失敗: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				cmd := make([]byte, 10)
				_, _ = io.ReadFull(c, cmd)
				var szBuf [4]byte
				for {
					if _, err := io.ReadFull(c, szBuf[:]); err != nil {
						return
					}
					sz := binary.BigEndian.Uint32(szBuf[:])
					if sz == 0 {
						break
					}
					_, _ = io.CopyN(io.Discard, c, int64(sz))
				}
				_, _ = c.Write([]byte(reply + "\x00"))
			}(conn)
		}
	}()
	return ln.Addr().String()
}

func TestClamAVInstreamCleanAndInfected(t *testing.T) {
	cleanAddr := startMockClamd(t, "stream: OK")
	res, err := scanner.NewClamAVClient(cleanAddr).ScanReader(context.Background(), bytes.NewBufferString("hello world"))
	if err != nil || !res.Clean {
		t.Fatalf("正常檔案應回傳 Clean=true，實際 err=%v res=%+v", err, res)
	}

	virusAddr := startMockClamd(t, "stream: Eicar-Test-Signature FOUND")
	res2, err := scanner.NewClamAVClient(virusAddr).ScanReader(context.Background(), bytes.NewBufferString("EICAR"))
	if err != nil || res2.Clean || res2.Signature != "Eicar-Test-Signature" {
		t.Fatalf("惡意樣本應偵測出病毒名稱，實際 err=%v res=%+v", err, res2)
	}
}
