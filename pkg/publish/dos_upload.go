// DOS（典枢对象存储）上传。
//
// 三步：getUploadEndpoint 要通道 → TUS（可续传）或 COS（分直传）→ finishUploadObject
// 收敛成 `dos://...` 逻辑地址。objectId 契约：dianshu/{userNo}/{timestampMs}/{fileName}，
// 服务端按该路径做归属校验。
//
// 参考实现：dsh-dianshu-market/lib/dos-upload.js。
//
// Author: zhyyao
package publish

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	tusVersion         = "1.0.0"
	tusChunkSize       = 2 * 1024 * 1024
	cosSliceSize       = 5 * 1024 * 1024
	dosBusinessSegment = "dianshu"
)

func dosLogf(log func(string, ...any), format string, args ...any) {
	if log != nil {
		log(format, args...)
	}
}

func sanitizeObjectIDSegment(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.NewReplacer("/", "_", "\\", "_").Replace(s)
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 {
			continue
		}
		b.WriteRune(r)
	}
	if strings.TrimSpace(b.String()) == "" {
		return "unknown"
	}
	return b.String()
}

// BuildObjectID 生成 DOS 对象路径（dianshu/{userNo}/{timestampMs}/{fileName}）。
func BuildObjectID(userNo, filePathOrName string, timestampMs int64) string {
	name := filepath.Base(strings.TrimSpace(filePathOrName))
	return dosBusinessSegment + "/" + sanitizeObjectIDSegment(userNo) + "/" +
		strconv.FormatInt(timestampMs, 10) + "/" + sanitizeObjectIDSegment(name)
}

// md5File 流式计算文件 MD5（小写 hex）。
func md5File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := md5.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// DOSUploader 对象存储上传器。
type DOSUploader struct {
	base  string
	token string
	hc    *http.Client
	log   func(string, ...any)
}

// NewDOSUploader 创建上传器。base 形如 https://dos.dianshudata.com。
func NewDOSUploader(base, token string, log func(string, ...any)) *DOSUploader {
	return &DOSUploader{
		base:  strings.TrimRight(strings.TrimSpace(base), "/"),
		token: token,
		hc:    &http.Client{},
		log:   log,
	}
}

type dosEnvelope struct {
	ResultCode *int            `json:"resultCode"`
	ResultDesc string          `json:"resultDesc"`
	Message    string          `json:"message"`
	Data       json.RawMessage `json:"data"`
}

// call 向 DOS 的 /dos/api/* 发 JSON 请求（成功码 100 / 200 都放行）。
func (u *DOSUploader) call(ctx context.Context, path string, body any) (json.RawMessage, error) {
	if u.token == "" {
		return nil, fmt.Errorf("未登录：上传需要典枢登录态")
	}
	rawBody, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("序列化请求体失败: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.base+path, bytes.NewReader(rawBody))
	if err != nil {
		return nil, fmt.Errorf("创建请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("token", u.token)
	req.Header.Set("Referer", "app://.")
	resp, err := u.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("DOS %s 请求失败: %w", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("DOS %s 读取响应失败: %w", path, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("DOS %s HTTP %d: %s", path, resp.StatusCode, trimHead(string(raw), 200))
	}
	var env dosEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("DOS %s 响应不是合法 JSON", path)
	}
	if env.ResultCode != nil && *env.ResultCode != 100 && *env.ResultCode != 200 {
		reason := env.ResultDesc
		if reason == "" {
			reason = env.Message
		}
		if reason == "" {
			reason = "未知错误"
		}
		return nil, fmt.Errorf("DOS %s 失败：%s", path, reason)
	}
	if len(env.Data) > 0 && string(env.Data) != "null" {
		return env.Data, nil
	}
	return raw, nil
}

// dosUploadParam 是 getUploadEndpoint 返回的 parameter。
type dosUploadParam struct {
	UploadURL   string            `json:"uploadUrl"`
	Headers     map[string]string `json:"headers"`
	CosKey      string            `json:"cosKey"`
	DynamicData struct {
		URL string `json:"url"`
	} `json:"dynamicData"`
}

type dosUploadEndpoint struct {
	Protocol  string         `json:"protocol"`
	Parameter dosUploadParam `json:"parameter"`
}

// UploadObject 上传一个本地文件，返回 DOS 逻辑地址。
func (u *DOSUploader) UploadObject(ctx context.Context, objectID, filePath, contentHash string) (string, int64, error) {
	if objectID == "" {
		return "", 0, fmt.Errorf("objectId 不能为空")
	}
	st, err := os.Stat(filePath)
	if err != nil {
		return "", 0, fmt.Errorf("读取待上传文件失败: %w", err)
	}
	total := st.Size()
	if total == 0 {
		return "", 0, fmt.Errorf("待上传文件为空 / empty file")
	}

	data, err := u.call(ctx, "/dos/api/getUploadEndpoint", map[string]any{
		"objectId": objectID, "businessCode": dosBusinessSegment,
	})
	if err != nil {
		return "", 0, err
	}
	var ep dosUploadEndpoint
	if err := json.Unmarshal(data, &ep); err != nil {
		return "", 0, fmt.Errorf("解析 DOS 上传通道失败: %w", err)
	}
	protocol := strings.ToLower(strings.TrimSpace(ep.Protocol))
	if protocol == "" {
		protocol = "cos"
	}

	if _, err := u.call(ctx, "/dos/api/startUploadObject", map[string]any{
		"objectId": objectID, "businessCode": dosBusinessSegment,
	}); err != nil {
		dosLogf(u.log, "[dos] startUploadObject 忽略错误：%v", err)
	}

	dosLogf(u.log, "[dos] 开始上传 %s（%.1f MiB，%s）", objectID, float64(total)/(1024*1024), protocol)
	switch protocol {
	case "cos":
		if err := u.cosUpload(ctx, ep.Parameter, filePath, total, objectID); err != nil {
			return "", 0, err
		}
	case "tus":
		if err := u.tusUpload(ctx, ep.Parameter.UploadURL, ep.Parameter.Headers, filePath, total, objectID); err != nil {
			return "", 0, err
		}
	default:
		return "", 0, fmt.Errorf("不支持的 DOS 上传协议：%s", protocol)
	}

	hash := contentHash
	if hash == "" {
		hash, err = md5File(filePath)
		if err != nil {
			return "", 0, fmt.Errorf("计算 MD5 失败: %w", err)
		}
	}
	doneData, err := u.call(ctx, "/dos/api/finishUploadObject", map[string]any{
		"objectId": objectID, "businessCode": dosBusinessSegment,
		"contentLength": total, "contentHash": hash,
	})
	if err != nil {
		return "", 0, err
	}
	var done struct {
		ObjectURL string `json:"objectUrl"`
		URL       string `json:"url"`
	}
	if err := json.Unmarshal(doneData, &done); err != nil {
		return "", 0, fmt.Errorf("解析 DOS 上传结果失败: %w", err)
	}
	objectURL := done.ObjectURL
	if objectURL == "" {
		objectURL = done.URL
	}
	if objectURL == "" {
		return "", 0, fmt.Errorf("DOS finishUploadObject 未返回 objectUrl")
	}
	dosLogf(u.log, "[dos] 上传完成 %s → %s", objectID, objectURL)
	return objectURL, total, nil
}

// ── TUS ─────────────────────────────────────────────────

func (u *DOSUploader) tusUpload(ctx context.Context, uploadURL string, extra map[string]string, filePath string, total int64, objectID string) error {
	if uploadURL == "" {
		return fmt.Errorf("DOS getUploadEndpoint 未返回 uploadUrl（tus）")
	}
	var offset int64
	location := uploadURL

	headReq, err := http.NewRequestWithContext(ctx, http.MethodHead, uploadURL, nil)
	if err == nil {
		for k, v := range extra {
			headReq.Header.Set(k, v)
		}
		headReq.Header.Set("Tus-Resumable", tusVersion)
		if headResp, err2 := u.hc.Do(headReq); err2 == nil {
			off := headResp.Header.Get("Upload-Offset")
			if headResp.StatusCode >= 200 && headResp.StatusCode < 300 && off != "" {
				if n, perr := strconv.ParseInt(strings.TrimSpace(off), 10, 64); perr == nil && n > 0 && n < total {
					offset = n
					if loc := headResp.Header.Get("Location"); loc != "" {
						location = loc
					}
				}
			}
			headResp.Body.Close()
		}
	}

	if offset == 0 {
		createReq, err := http.NewRequestWithContext(ctx, http.MethodPost, uploadURL, nil)
		if err != nil {
			return fmt.Errorf("创建 TUS 会话请求失败: %w", err)
		}
		for k, v := range extra {
			createReq.Header.Set(k, v)
		}
		createReq.Header.Set("Tus-Resumable", tusVersion)
		createReq.Header.Set("Upload-Length", strconv.FormatInt(total, 10))
		createReq.Header.Set("Upload-Metadata", "objectId "+base64.StdEncoding.EncodeToString([]byte(objectID)))
		createResp, err := u.hc.Do(createReq)
		if err != nil {
			return fmt.Errorf("TUS 创建上传请求失败: %w", err)
		}
		createResp.Body.Close()
		if createResp.StatusCode != http.StatusOK && createResp.StatusCode != http.StatusCreated {
			return fmt.Errorf("TUS 创建上传失败：HTTP %d", createResp.StatusCode)
		}
		if loc := createResp.Header.Get("Location"); loc != "" {
			if baseURL, perr := url.Parse(uploadURL); perr == nil {
				if ref, rerr := url.Parse(loc); rerr == nil {
					location = baseURL.ResolveReference(ref).String()
				} else {
					return fmt.Errorf("TUS 返回的 Location 非法: %w", rerr)
				}
			}
		}
	}

	f, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("打开待上传文件失败: %w", err)
	}
	defer f.Close()

	for offset < total {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("上传已取消 / aborted")
		}
		n := int64(tusChunkSize)
		if total-offset < n {
			n = total - offset
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPatch, location, io.NewSectionReader(f, offset, n))
		if err != nil {
			return fmt.Errorf("创建 TUS 分块请求失败: %w", err)
		}
		for k, v := range extra {
			req.Header.Set(k, v)
		}
		req.Header.Set("Tus-Resumable", tusVersion)
		req.Header.Set("Upload-Offset", strconv.FormatInt(offset, 10))
		req.Header.Set("Content-Type", "application/offset-octet-stream")
		req.ContentLength = n
		resp, err := u.hc.Do(req)
		if err != nil {
			return fmt.Errorf("TUS 分块上传请求失败: %w", err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
			return fmt.Errorf("TUS 分块上传失败：HTTP %d", resp.StatusCode)
		}
		if next := resp.Header.Get("Upload-Offset"); next != "" {
			v, perr := strconv.ParseInt(strings.TrimSpace(next), 10, 64)
			if perr != nil || v <= offset {
				return fmt.Errorf("TUS 返回的 offset 没有前进，终止")
			}
			offset = v
		} else {
			offset += n
		}
	}
	return nil
}

// ── COS ─────────────────────────────────────────────────

func cosEncode(s string) string {
	// 与 encodeURIComponent 对齐：空格必须 %20（不是 +）；! ' ( ) * 也要编码。
	e := url.QueryEscape(s)
	return strings.ReplaceAll(e, "+", "%20")
}

type cosAuthParams struct {
	secretID     string
	secretKey    string
	sessionToken string
	method       string
	key          string
	bucket       string
	region       string
	query        map[string]string
	keyTime      string
	expires      int64
}

func cosAuthorization(p cosAuthParams) string {
	expires := p.expires
	if expires <= 0 {
		expires = 900
	}
	now := time.Now().Unix() - 1
	keyTime := p.keyTime
	if keyTime == "" {
		keyTime = fmt.Sprintf("%d;%d", now, now+expires)
	}
	headers := map[string]string{"host": p.bucket + ".cos." + p.region + ".myqcloud.com"}
	if p.sessionToken != "" {
		headers["x-cos-security-token"] = p.sessionToken
	}
	lowerQuery := make(map[string]string, len(p.query))
	for k, v := range p.query {
		lowerQuery[strings.ToLower(k)] = v
	}
	sortedHeaders := make([]string, 0, len(headers))
	for k := range headers {
		sortedHeaders = append(sortedHeaders, k)
	}
	sort.Strings(sortedHeaders)
	sortedQuery := make([]string, 0, len(lowerQuery))
	for k := range lowerQuery {
		sortedQuery = append(sortedQuery, k)
	}
	sort.Strings(sortedQuery)

	headerParts := make([]string, 0, len(sortedHeaders))
	for _, k := range sortedHeaders {
		headerParts = append(headerParts, cosEncode(k)+"="+headers[k])
	}
	queryParts := make([]string, 0, len(sortedQuery))
	for _, k := range sortedQuery {
		queryParts = append(queryParts, cosEncode(k)+"="+cosEncode(lowerQuery[k]))
	}
	headerStr := strings.Join(headerParts, "&")
	queryStr := strings.Join(queryParts, "&")

	formatString := strings.Join([]string{
		strings.ToLower(p.method), "/" + p.key, queryStr, headerStr, "",
	}, "\n")
	formatHash := sha1.Sum([]byte(formatString))
	stringToSign := "sha1\n" + keyTime + "\n" + hex.EncodeToString(formatHash[:]) + "\n"
	signKey := hmacSHA1Hex(p.secretKey, keyTime)
	signature := hmacSHA1Hex(signKey, stringToSign)
	return strings.Join([]string{
		"q-sign-algorithm=sha1",
		"q-ak=" + p.secretID,
		"q-sign-time=" + keyTime,
		"q-key-time=" + keyTime,
		"q-header-list=" + strings.Join(sortedHeaders, ";"),
		"q-url-param-list=" + strings.Join(sortedQuery, ";"),
		"q-signature=" + signature,
	}, "&")
}

func hmacSHA1Hex(key, data string) string {
	mac := hmac.New(sha1.New, []byte(key))
	mac.Write([]byte(data))
	return hex.EncodeToString(mac.Sum(nil))
}

type cosCredential struct {
	SecretID     string `json:"secretId"`
	SecretKey    string `json:"secretKey"`
	SessionToken string `json:"sessionToken"`
	Bucket       string `json:"bucket"`
	Region       string `json:"region"`
	CosKey       string `json:"cosKey"`
}

func (u *DOSUploader) fetchCosCredential(ctx context.Context, credURL, cosKey string) (*cosCredential, error) {
	body, err := json.Marshal(map[string]any{"cosKey": cosKey})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, credURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("创建临时密钥请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if u.token != "" {
		req.Header.Set("token", u.token)
	}
	resp, err := u.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("取 COS 临时密钥请求失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("取 COS 临时密钥失败: 读取响应失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("取 COS 临时密钥失败：HTTP %d %s", resp.StatusCode, trimHead(string(raw), 200))
	}
	var env struct {
		ResultCode *int            `json:"resultCode"`
		ResultDesc string          `json:"resultDesc"`
		Message    string          `json:"message"`
		Data       json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("取 COS 临时密钥的响应不是合法 JSON")
	}
	if env.ResultCode != nil && *env.ResultCode != 100 && *env.ResultCode != 200 {
		reason := env.ResultDesc
		if reason == "" {
			reason = env.Message
		}
		if reason == "" {
			reason = fmt.Sprintf("resultCode=%d", *env.ResultCode)
		}
		return nil, fmt.Errorf("取 COS 临时密钥失败：%s", reason)
	}
	data := env.Data
	if len(data) == 0 || string(data) == "null" {
		data = raw
	}
	var cred cosCredential
	if err := json.Unmarshal(data, &cred); err != nil {
		return nil, fmt.Errorf("解析 COS 临时密钥失败: %w", err)
	}
	if cred.SecretID == "" || cred.SecretKey == "" {
		return nil, fmt.Errorf("COS 临时密钥缺少 secretId/secretKey")
	}
	if cred.CosKey == "" {
		cred.CosKey = cosKey
	}
	return &cred, nil
}

var xmlTagRe = func(tag string) *regexp.Regexp {
	return regexp.MustCompile("<" + tag + ">([\\s\\S]*?)</" + tag + ">")
}

func xmlTag(xml, tag string) string {
	m := xmlTagRe(tag).FindStringSubmatch(xml)
	if len(m) >= 2 {
		return m[1]
	}
	return ""
}

func (u *DOSUploader) cosUpload(ctx context.Context, parameter dosUploadParam, filePath string, total int64, objectID string) error {
	if parameter.DynamicData.URL == "" {
		return fmt.Errorf("COS 通道缺少 dynamicData.url（临时密钥地址）")
	}
	cred, err := u.fetchCosCredential(ctx, parameter.DynamicData.URL, parameter.CosKey)
	if err != nil {
		return err
	}
	if cred.Bucket == "" || cred.Region == "" {
		return fmt.Errorf("COS 临时密钥缺少 bucket/region")
	}
	host := cred.Bucket + ".cos." + cred.Region + ".myqcloud.com"
	urlPath := encodeCOSKeyPath(cred.CosKey)
	base := "https://" + host + "/" + urlPath
	publicHeaders := map[string]string{}
	if cred.SessionToken != "" {
		publicHeaders["x-cos-security-token"] = cred.SessionToken
	}

	if total > cosSliceSize {
		auth := cosAuthorization(cosAuthParams{
			secretID: cred.SecretID, secretKey: cred.SecretKey, sessionToken: cred.SessionToken,
			method: http.MethodPost, key: cred.CosKey, bucket: cred.Bucket, region: cred.Region,
			query: map[string]string{"uploads": ""},
		})
		if err := u.cosMultipartUpload(ctx, cred, publicHeaders, auth, base, filePath, total); err != nil {
			return err
		}
	} else {
		auth := cosAuthorization(cosAuthParams{
			secretID: cred.SecretID, secretKey: cred.SecretKey, sessionToken: cred.SessionToken,
			method: http.MethodPut, key: cred.CosKey, bucket: cred.Bucket, region: cred.Region,
		})
		f, err := os.Open(filePath)
		if err != nil {
			return fmt.Errorf("打开待上传文件失败: %w", err)
		}
		defer f.Close()
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, base, f)
		if err != nil {
			return fmt.Errorf("创建 COS 上传请求失败: %w", err)
		}
		req.ContentLength = total
		for k, v := range publicHeaders {
			req.Header.Set(k, v)
		}
		req.Header.Set("Authorization", auth)
		req.Header.Set("Content-Type", "application/octet-stream")
		resp, err := u.hc.Do(req)
		if err != nil {
			return fmt.Errorf("COS 单文件上传请求失败: %w", err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("COS 单文件上传失败：HTTP %d %s", resp.StatusCode, trimHead(string(raw), 200))
		}
	}
	dosLogf(u.log, "[cos] 上传完成 %s（%s）", objectID, cred.CosKey)
	return nil
}

func encodeCOSKeyPath(key string) string {
	parts := strings.Split(key, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

type cosPart struct {
	number int
	etag   string
}

func (u *DOSUploader) cosMultipartUpload(ctx context.Context, cred *cosCredential, publicHeaders map[string]string, initAuth, base, filePath string, total int64) error {
	initReq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"?uploads", nil)
	if err != nil {
		return fmt.Errorf("创建 COS 初始化请求失败: %w", err)
	}
	initReq.ContentLength = 0
	for k, v := range publicHeaders {
		initReq.Header.Set(k, v)
	}
	initReq.Header.Set("Authorization", initAuth)
	initResp, err := u.hc.Do(initReq)
	if err != nil {
		return fmt.Errorf("COS 初始化分块上传请求失败: %w", err)
	}
	initXML, _ := io.ReadAll(initResp.Body)
	initResp.Body.Close()
	if initResp.StatusCode < 200 || initResp.StatusCode >= 300 {
		return fmt.Errorf("COS 初始化分块上传失败：HTTP %d %s", initResp.StatusCode, trimHead(string(initXML), 200))
	}
	uploadID := xmlTag(string(initXML), "UploadId")
	if uploadID == "" {
		return fmt.Errorf("COS 初始化分块上传没有返回 UploadId")
	}

	f, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("打开待上传文件失败: %w", err)
	}
	defer f.Close()

	var parts []cosPart
	var offset int64
	partNumber := 1
	for offset < total {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("上传已取消 / aborted")
		}
		n := int64(cosSliceSize)
		if total-offset < n {
			n = total - offset
		}
		partAuth := cosAuthorization(cosAuthParams{
			secretID: cred.SecretID, secretKey: cred.SecretKey, sessionToken: cred.SessionToken,
			method: http.MethodPut, key: cred.CosKey, bucket: cred.Bucket, region: cred.Region,
			query: map[string]string{"partNumber": strconv.Itoa(partNumber), "uploadId": uploadID},
		})
		partURL := base + "?partNumber=" + strconv.Itoa(partNumber) + "&uploadId=" + url.QueryEscape(uploadID)
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, partURL, io.NewSectionReader(f, offset, n))
		if err != nil {
			return fmt.Errorf("创建 COS 分片请求失败: %w", err)
		}
		req.ContentLength = n
		for k, v := range publicHeaders {
			req.Header.Set(k, v)
		}
		req.Header.Set("Authorization", partAuth)
		resp, err := u.hc.Do(req)
		if err != nil {
			return fmt.Errorf("COS 上传分片 %d 请求失败: %w", partNumber, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("COS 上传分片 %d 失败：HTTP %d %s", partNumber, resp.StatusCode, trimHead(string(raw), 200))
		}
		etag := strings.Trim(resp.Header.Get("ETag"), `"`)
		parts = append(parts, cosPart{number: partNumber, etag: etag})
		offset += n
		partNumber++
		dosLogf(u.log, "[cos] 分片 %d 完成 %.1f MiB", partNumber-1, float64(offset)/(1024*1024))
	}
	sort.Slice(parts, func(i, j int) bool { return parts[i].number < parts[j].number })
	var xmlBuf strings.Builder
	xmlBuf.WriteString("<CompleteMultipartUpload>")
	for _, p := range parts {
		fmt.Fprintf(&xmlBuf, "<Part><PartNumber>%d</PartNumber><ETag>\"%s\"</ETag></Part>", p.number, p.etag)
	}
	xmlBuf.WriteString("</CompleteMultipartUpload>")

	completeAuth := cosAuthorization(cosAuthParams{
		secretID: cred.SecretID, secretKey: cred.SecretKey, sessionToken: cred.SessionToken,
		method: http.MethodPost, key: cred.CosKey, bucket: cred.Bucket, region: cred.Region,
		query: map[string]string{"uploadId": uploadID},
	})
	completeReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		base+"?uploadId="+url.QueryEscape(uploadID), strings.NewReader(xmlBuf.String()))
	if err != nil {
		return fmt.Errorf("创建 COS 合并分片请求失败: %w", err)
	}
	for k, v := range publicHeaders {
		completeReq.Header.Set(k, v)
	}
	completeReq.Header.Set("Authorization", completeAuth)
	completeReq.Header.Set("Content-Type", "application/xml")
	completeResp, err := u.hc.Do(completeReq)
	if err != nil {
		return fmt.Errorf("COS 合并分片请求失败: %w", err)
	}
	completeXML, _ := io.ReadAll(completeResp.Body)
	completeResp.Body.Close()
	if completeResp.StatusCode < 200 || completeResp.StatusCode >= 300 {
		return fmt.Errorf("COS 合并分片失败：HTTP %d %s", completeResp.StatusCode, trimHead(string(completeXML), 200))
	}
	return nil
}
