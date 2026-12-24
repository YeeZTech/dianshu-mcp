// 数据集元数据编辑：先取详情做基线，合并改动后走 /dataset/new/save（带 id）。
//
// 与站点的编辑页（myDataDetail/:id → EditData 组件）行为对齐：
//   - pattern（文件后缀）与数据文件本身不可改，编辑 = 纯元数据提交；
//   - body 必带 id/datasetName/price/pattern/tag/description/descFormat/
//     imageList/auditType，datasetSize 有值才带，rcrFromSeller 缺省继承详情；
//   - 站点在编辑提交时会用 keystore 私钥对评估算法重签 estimateAlgorithmList，
//     该字段可选：实测省略它服务端同样接受（重新上架流程同样不带也被接受），
//     因此这里不重签，避免依赖 keystore。
//
// 状态机注意（实测 test 环境）：编辑保存成功后 datasetStatus 变 3（待审核），
// 与重新上架一致，需要再过一轮平台审核。
//
// v1.1.0-edit_dataset
//
// Author: zhyyao
package dianshu

import (
	"context"
	"fmt"
	"strings"
)

// DatasetEdit 编辑载荷：全部字段可选，nil / 空 表示「不改动，沿用线上值」。
type DatasetEdit struct {
	DatasetName   *string  // 数据集名称
	Price         *float64 // 售价（元），站点最小 0.1
	Tag           *string  // 标签，已归一化为分号分隔
	Description   *string  // 数据集说明正文
	DescFormat    *string  // 说明格式：html / markdown
	ImageURLs     []string // 非空 = 整体替换封面（按顺序 imageOrder 1..n）
	RCRFromSeller *float64 // 卖方佣金比例，站点范围 0~90
}

// EditDataset 提交数据集元数据编辑。
// 未提供的字段从当前详情继承，提交的是完整 body（站点就是全量重交）。
func (c *APIClient) EditDataset(ctx context.Context, datasetID int, edit DatasetEdit) error {
	detail, err := c.getMyDatasetDetail(ctx, datasetID)
	if err != nil {
		return err
	}
	if detail == nil {
		return fmt.Errorf("查询数据集详情失败: 返回为空")
	}
	// 审核中的数据改了对审核结果没意义，站点编辑页也没做入口限制，这里拦一道。
	// 老数据缺 datasetStatus（=0）时不拦，交给服务端判定（与 delist 一致）。
	if detail.DatasetStatus == DatasetStatusPending {
		return fmt.Errorf("数据集正在审核中，不能编辑；请等审核结束")
	}

	id := detail.ID
	if id == 0 {
		id = datasetID
	}

	// ── 合并：改动优先，否则继承线上值 ──────────────────────
	name := detail.DatasetName
	if edit.DatasetName != nil && strings.TrimSpace(*edit.DatasetName) != "" {
		name = strings.TrimSpace(*edit.DatasetName)
	}
	price := detail.Price
	if edit.Price != nil {
		price = *edit.Price
	}
	tag := detail.Tag
	if edit.Tag != nil {
		tag = *edit.Tag
	}
	desc := detail.Description
	if edit.Description != nil && *edit.Description != "" {
		desc = *edit.Description
	}
	// 格式判定优先级：显式指定 > 改了正文按正文形态 > 继承详情 > 按最终正文兜底。
	format := detail.DescFormat
	switch {
	case edit.DescFormat != nil:
		format = *edit.DescFormat
	case edit.Description != nil && *edit.Description != "":
		// 站点编辑页富文本 / Markdown 是两个页签，切页签即切格式；
		// 这里按内容形态判定，避免 HTML 正文配 markdown 格式（或反之）。
		format = detectDescFormat(desc)
	case format != "html" && format != "markdown":
		format = detectDescFormat(desc)
	}

	images := detail.ImageList
	if len(edit.ImageURLs) > 0 {
		images = make([]DatasetImage, 0, len(edit.ImageURLs))
		for i, u := range edit.ImageURLs {
			images = append(images, DatasetImage{ImageURL: u, ImageOrder: i + 1})
		}
	}
	// 站点编辑校验 imageList 必填非空；线上老数据可能没有图，提前给出人话提示。
	if len(images) == 0 {
		return fmt.Errorf("数据集缺少封面图，编辑要求至少一张 imageList；请先通过发布流程补封面")
	}

	auditType := 0
	if detail.AuditType == 1 {
		auditType = 1 // 自建服务器审计模式不可在编辑里改（站点编辑页不渲染高级选项）
	}

	body := map[string]interface{}{
		"id":          id,
		"datasetName": name,
		"price":       price,
		"pattern":     detail.Pattern, // 文件后缀不可改，原样回传
		"tag":         tag,
		"description": desc,
		"descFormat":  format,
		"imageList":   images,
		"auditType":   auditType,
	}
	if detail.DatasetSize > 0 {
		body["datasetSize"] = detail.DatasetSize
	}
	// rcrFromSeller：显式改动优先；否则继承详情（详情为 null 时不带该键，
	// 避免把「未设置分佣」覆盖成 0——与 relistDataset 同款处理）。
	if edit.RCRFromSeller != nil {
		body["rcrFromSeller"] = *edit.RCRFromSeller
	} else if detail.RCRFromSeller != nil {
		body["rcrFromSeller"] = detail.RCRFromSeller
	}

	return c.postDatasetAction(ctx, "/dataset/new/save", body)
}

// detectDescFormat 按正文形态猜说明格式：出现 HTML 标签按 html，否则 markdown。
// 与站点编辑页的正则判定同款（/<\/?[a-z][\s\S]*>/i 的简化版）。
func detectDescFormat(desc string) string {
	// 不引 regexp，简单找 "<字母" 或 "</" 形态即可满足启发式。
	lower := strings.ToLower(desc)
	for i := 0; i+1 < len(lower); i++ {
		if lower[i] != '<' {
			continue
		}
		j := i + 1
		if lower[j] == '/' {
			j++
		}
		if j < len(lower) && lower[j] >= 'a' && lower[j] <= 'z' {
			return "html"
		}
	}
	return "markdown"
}
