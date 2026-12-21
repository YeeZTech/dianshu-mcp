package publish

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// TestUploadObjectTUS 通过 TUS 通道走完 getUploadEndpoint → startUploadObject →
// 分块上传 → finishUploadObject 全流程，确认 DOS 响应信封解析与 objectUrl 返回。
func TestUploadObjectTUS(t *testing.T) {
	payload := []byte("hello publish data")
	file := filepath.Join(t.TempDir(), "data.sealed")
	if err := os.WriteFile(file, payload, 0o600); err != nil {
		t.Fatal(err)
	}

	var srv *httptest.Server
	var uploaded bytes.Buffer
	var finishContentLength int64
	var finishContentHash string

	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/dos/api/getUploadEndpoint":
			fmt.Fprintf(w, `{"resultCode":200,"data":{"protocol":"tus","parameter":{"uploadUrl":"%s/tus","headers":{"X-Auth":"abc"}}}}`, srv.URL)
		case "/dos/api/startUploadObject":
			io.WriteString(w, `{"resultCode":100,"data":{}}`)
		case "/tus", "/tus/session-1":
			if r.Header.Get("X-Auth") != "abc" {
				t.Errorf("TUS 请求缺少 endpoint header")
			}
			switch r.Method {
			case http.MethodHead:
				w.Header().Set("Upload-Offset", "0")
				w.WriteHeader(http.StatusOK)
			case http.MethodPost:
				w.Header().Set("Location", "/tus/session-1")
				w.WriteHeader(http.StatusCreated)
			case http.MethodPatch:
				uploaded.Write(body)
				w.Header().Set("Upload-Offset", strconv.Itoa(uploaded.Len()))
				w.WriteHeader(http.StatusNoContent)
			default:
				t.Errorf("unexpected TUS method %s", r.Method)
			}
		case "/dos/api/finishUploadObject":
			var req struct {
				ContentLength int64  `json:"contentLength"`
				ContentHash   string `json:"contentHash"`
			}
			_ = json.Unmarshal(body, &req)
			finishContentLength = req.ContentLength
			finishContentHash = req.ContentHash
			io.WriteString(w, `{"resultCode":100,"data":{"objectUrl":"dos://bucket/object-1"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	u := NewDOSUploader(srv.URL, "token", func(string, ...any) {})
	objectURL, size, err := u.UploadObject(context.Background(), "dianshu/u1/1/data.sealed", file, "")
	if err != nil {
		t.Fatalf("UploadObject: %v", err)
	}
	if objectURL != "dos://bucket/object-1" {
		t.Fatalf("objectUrl = %q", objectURL)
	}
	if size != int64(len(payload)) {
		t.Fatalf("size = %d, want %d", size, len(payload))
	}
	if !bytes.Equal(uploaded.Bytes(), payload) {
		t.Fatalf("上传内容不一致")
	}
	sum := md5.Sum(payload)
	if finishContentHash != hex.EncodeToString(sum[:]) {
		t.Fatalf("finish contentHash = %q", finishContentHash)
	}
	if finishContentLength != int64(len(payload)) {
		t.Fatalf("finish contentLength = %d", finishContentLength)
	}
}
