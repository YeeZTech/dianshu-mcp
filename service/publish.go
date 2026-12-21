// 发布数据：service 层接线与展示文案。
//
// 只在用户明确同意草案之后才调用 ConfirmPublish；发布不可撤销。
//
// Author: zhyyao
package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"dianshu-mcp/dianshu"
	"dianshu-mcp/pkg/publish"
)

// publishDeps 组装发布链路需要的外部依赖（token 与用户信息从当前登录态取）。
func (s *Service) publishDeps() (publish.Deps, error) {
	all := s.cookies()
	token := all["token"]
	if strings.TrimSpace(token) == "" {
		return publish.Deps{}, fmt.Errorf("未登录：发布数据需要典枢登录态")
	}
	return publish.Deps{
		Token:     token,
		APIBase:   s.cfg.BaseAPIURL,
		SiteBase:  strings.TrimRight(s.cfg.WebURL, "/"),
		DOSBase:   s.cfg.BaseDOSURL,
		OutputDir: s.cfg.OutputDir,
		GetUserInfo: func(ctx context.Context) (*dianshu.UserInfo, error) {
			return dianshu.GetUserInfo(ctx, all)
		},
		Log: func(format string, args ...any) {
			// 发布链路不打日志，避免把凭据等敏感信息带出去。
			_ = format
			_ = args
		},
	}, nil
}

// PreparePublish 生成发布草案（第一步，只读）。
// 返回给模型/用户的草案文本：必须原样展示，等用户明确同意后才能调用 ConfirmPublish。
func (s *Service) PreparePublish(args publish.Args) (string, error) {
	deps, err := s.publishDeps()
	if err != nil {
		return "", err
	}
	res, err := publish.Prepare(deps, args)
	if err != nil {
		return "", err
	}
	return FormatDraft(res), nil
}

// ConfirmPublish 用户确认后真正发布（第二步，不可撤销）。
func (s *Service) ConfirmPublish(draftID, confirmCode string) (string, error) {
	deps, err := s.publishDeps()
	if err != nil {
		return "", err
	}
	res, err := publish.Confirm(deps, draftID, confirmCode)
	if err != nil {
		return "", err
	}
	return FormatResult(res), nil
}

// FormatDraft 渲染发布草案（只读展示，不发起任何网络/文件写操作）。
func FormatDraft(res *publish.PrepareResult) string {
	d := res.Draft
	a := d.Args
	var b strings.Builder
	b.WriteString("📝 发布草案（尚未发布，等你确认）\n\n")
	b.WriteString("名称：" + a.Name + "\n")
	b.WriteString(fmt.Sprintf("价格：¥%v\n", a.Price))
	b.WriteString("文件类型：" + a.Pattern + "\n")
	if res.EnvAPI != "" || res.EnvDOS != "" {
		api := res.EnvAPI
		if api == "" {
			api = "（未配置）"
		}
		dos := res.EnvDOS
		if dos == "" {
			dos = "（未配置）"
		}
		b.WriteString("环境：" + api + " / DOS " + dos + "\n")
	}
	desc := []rune(a.Description)
	if len(desc) == 0 {
		b.WriteString("说明：（无）\n")
	} else {
		snippet := string(desc)
		if len(desc) > 120 {
			snippet = string(desc[:120]) + "…"
		}
		format := "HTML"
		if a.DescFormat == "markdown" {
			format = "Markdown"
		}
		b.WriteString(fmt.Sprintf("说明：%s（%d 字，%s）\n", snippet, len(desc), format))
	}
	if a.DescriptionTxt != "" {
		txt := []rune(a.DescriptionTxt)
		if len(txt) > 100 {
			txt = append(txt[:100], '…')
		}
		b.WriteString("纯文本说明：" + string(txt) + "\n")
	}
	if a.Tag == "" {
		b.WriteString("标签：（无）\n")
	} else {
		b.WriteString("标签：" + a.Tag + "\n")
	}
	b.WriteString("封面：")
	if len(d.CoverItems) == 0 {
		b.WriteString("（无）\n")
	} else {
		parts := make([]string, 0, len(d.CoverItems))
		for _, c := range d.CoverItems {
			if c.Kind == "url" {
				parts = append(parts, c.Value)
			} else {
				parts = append(parts, fmt.Sprintf("%s（本地 %s，确认时会上传到站点图床）", c.Value, humanBytes(c.Bytes)))
			}
		}
		b.WriteString(strings.Join(parts, "；") + "\n")
	}
	st := "单文件"
	if d.SourceType == "directory" {
		st = "目录"
	}
	b.WriteString(fmt.Sprintf("源：%s（%s，%d 个文件，%s）\n", d.Source, st, d.FileCount, humanBytes(d.PlainBytes)))
	b.WriteString("封装后大小（估算）：" + humanBytes(d.SealedBytesEstimate) + "\n")
	b.WriteString("交付方式：公开（SL_PERMISSIVE）\n")
	auditMode := "平台审计"
	if a.AuditType == 1 {
		auditMode = "自有服务器审计"
	}
	b.WriteString("审计：" + auditMode)
	if a.AuditType == 1 {
		b.WriteString(fmt.Sprintf("（服务器 %s，公钥 %s）", a.ServerURL, shaShort(a.ServerPublicKey)))
	} else {
		b.WriteString(fmt.Sprintf("（PKEY %s，来自%s）", shaShort(a.PKey), d.PKeySource))
	}
	b.WriteString("\n")
	b.WriteString(fmt.Sprintf("评估算法：#%d %s（hash %s…）\n", a.AlgorithmID, d.AlgorithmName, shaShort(a.AlgorithmHash)))
	b.WriteString(fmt.Sprintf("分佣：卖家 %v%%", a.RCRFromSeller))
	if a.DatasetChargeRatio != nil {
		b.WriteString(fmt.Sprintf("，数据集分佣 %v%%", *a.DatasetChargeRatio))
	}
	b.WriteString("\n")
	b.WriteString("──────────────\n")
	remain := (d.ExpiresAt - time.Now().UnixMilli()) / 60000
	if remain < 0 {
		remain = 0
	}
	b.WriteString(fmt.Sprintf("确认码：%s（%d 分钟内有效，只能用一次）\n", res.ConfirmCode, remain))
	b.WriteString("草案 id：" + d.DraftID + "\n")
	b.WriteString("\n以上步骤没有上传、建集、上链。只有你明确同意后，调用 publish_confirm（draftId + confirmCode）才会真正发布；发布不可撤销。")
	return b.String()
}

// FormatResult 渲染发布完成结果。
func FormatResult(r *publish.Result) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("✅ 发布完成：#%d\n", r.DatasetID))
	b.WriteString("名称：" + r.DatasetName + "\n")
	b.WriteString("编码：" + r.DatasetCode + "\n")
	b.WriteString(fmt.Sprintf("大小：%s（封装后 %s）\n", humanBytes(r.DatasetActualSize), humanBytes(r.DatasetSize)))
	b.WriteString("安全等级：" + r.SecurityLevel + "\n")
	b.WriteString("封装文件：" + r.SealedFileURI + "\n")
	b.WriteString("元信息：" + r.MetaFileURI + "\n")
	b.WriteString("数据哈希：" + r.DataHash + "\n")
	b.WriteString(fmt.Sprintf("上链：publishStatus=%d", r.Transaction.PublishStatus))
	if r.Transaction.TxHash != "" {
		b.WriteString(" tx=" + r.Transaction.TxHash)
	}
	b.WriteString("\n")
	b.WriteString("页面：" + r.URL + "\n")
	return strings.TrimRight(b.String(), "\n")
}

// humanBytes 人类可读的字节数。
func humanBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KiB", "MiB", "GiB", "TiB"}
	f := float64(n)
	i := -1
	for f >= 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	return fmt.Sprintf("%.1f %s", f, units[i])
}

// shaShort 展示用：公钥/哈希只露前 8 后 8 位。
func shaShort(s string) string {
	s = strings.TrimPrefix(s, "0x")
	if len(s) <= 20 {
		return s
	}
	return s[:8] + "…" + s[len(s)-8:]
}
