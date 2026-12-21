package publish

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// TestCOSAuthorizationMatchesJS 用与插件 lib/dos-upload.js 相同的入参算出签名，
// 两边应逐字节一致（固定 keyTime，避免依赖当前时间）。
func TestCOSAuthorizationMatchesJS(t *testing.T) {
	got := cosAuthorization(cosAuthParams{
		secretID: "AKIDTEST", secretKey: "SECRETTEST", method: "PUT",
		key: "dos/a.txt", bucket: "b-123", region: "ap-guangzhou",
		keyTime: "1700000000;1700000900",
	})
	want := "q-sign-algorithm=sha1&q-ak=AKIDTEST&q-sign-time=1700000000;1700000900&q-key-time=1700000000;1700000900&q-header-list=host&q-url-param-list=&q-signature=2744953bd8e554fe2c652e29f261d24df9f027f0"
	if got != want {
		t.Fatalf("PUT 签名不一致\n got: %s\nwant: %s", got, want)
	}

	got = cosAuthorization(cosAuthParams{
		secretID: "AKIDTEST", secretKey: "SECRETTEST", sessionToken: "tok", method: "POST",
		key: "dos/a b/c.txt", bucket: "b-123", region: "ap-guangzhou",
		query:   map[string]string{"partNumber": "2", "uploadId": "u/1+2"},
		keyTime: "1700000000;1700000900",
	})
	want = "q-sign-algorithm=sha1&q-ak=AKIDTEST&q-sign-time=1700000000;1700000900&q-key-time=1700000000;1700000900&q-header-list=host;x-cos-security-token&q-url-param-list=partnumber;uploadid&q-signature=01754874bfd7d3bb74e138dfdce25277af6fa688"
	if got != want {
		t.Fatalf("分块签名不一致\n got: %s\nwant: %s", got, want)
	}
}

// TestTUSUploadFlow 走一遍 HEAD 探测 → POST 创建 → 2 次 PATCH 分块上传，
// 校验状态码处理和 Upload-Offset 前进。
func TestTUSUploadFlow(t *testing.T) {
	data := bytes.Repeat([]byte("a"), tusChunkSize+10)
	file := filepath.Join(t.TempDir(), "data.bin")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var received bytes.Buffer
	created, patched := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Tus-Resumable") != tusVersion {
			t.Errorf("缺少 Tus-Resumable: %s", r.Header.Get("Tus-Resumable"))
		}
		if r.Header.Get("X-Test") != "1" {
			t.Errorf("缺少 endpoint 的额外 header")
		}
		switch r.Method {
		case http.MethodHead:
			w.Header().Set("Upload-Offset", "0")
			w.WriteHeader(http.StatusOK)
		case http.MethodPost:
			created++
			if r.URL.Path != "/upload" {
				t.Errorf("POST path = %s", r.URL.Path)
			}
			if r.Header.Get("Upload-Length") != strconv.Itoa(len(data)) {
				t.Errorf("Upload-Length = %s", r.Header.Get("Upload-Length"))
			}
			md := r.Header.Get("Upload-Metadata")
			if !strings.HasPrefix(md, "objectId ") || !strings.HasSuffix(md, "b2JqLzE=") {
				t.Errorf("Upload-Metadata = %q", md)
			}
			w.Header().Set("Location", "/upload/session-1")
			w.WriteHeader(http.StatusCreated)
		case http.MethodPatch:
			patched++
			if r.URL.Path != "/upload/session-1" {
				t.Errorf("PATCH path = %s", r.URL.Path)
			}
			if r.Header.Get("Content-Type") != "application/offset-octet-stream" {
				t.Errorf("Content-Type = %s", r.Header.Get("Content-Type"))
			}
			if r.Header.Get("Upload-Offset") != strconv.Itoa(received.Len()) {
				t.Errorf("Upload-Offset = %s, want %d", r.Header.Get("Upload-Offset"), received.Len())
			}
			body, _ := io.ReadAll(r.Body)
			received.Write(body)
			w.Header().Set("Upload-Offset", strconv.Itoa(received.Len()))
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
	}))
	defer srv.Close()

	u := NewDOSUploader(srv.URL, "token", func(string, ...any) {})
	if err := u.tusUpload(context.Background(), srv.URL+"/upload", map[string]string{"X-Test": "1"}, file, int64(len(data)), "obj/1"); err != nil {
		t.Fatalf("tusUpload: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if created != 1 || patched != 2 {
		t.Fatalf("created=%d patched=%d, want 1/2", created, patched)
	}
	if !bytes.Equal(received.Bytes(), data) {
		t.Fatalf("上传内容不一致：got %d bytes, want %d bytes", received.Len(), len(data))
	}
}

// TestBuildObjectID 确认对象路径的归属段与文件名清洗。
func TestBuildObjectID(t *testing.T) {
	got := BuildObjectID("u/1", "/tmp/a b.sealed", 1700000000000)
	if got != "dianshu/u_1/1700000000000/a b.sealed" {
		t.Fatalf("BuildObjectID = %q", got)
	}
}
