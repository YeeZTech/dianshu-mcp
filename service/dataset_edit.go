// 数据集元数据编辑 / 删除：service 层参数校验、标签归一化与成功文案。
//
// v1.1.0-edit_dataset
//
// Author: zhyyao
package service

import (
	"context"
	"fmt"
	"strings"

	"dianshu-mcp/dianshu"
	"dianshu-mcp/pkg/publish"
)

// EditDatasetArgs 编辑数据集的入参（全部可选，缺省字段沿用线上值）。
type EditDatasetArgs struct {
	DatasetName   *string
	Price         *float64
	Tag           *string
	Description   *string
	DescFormat    *string
	ImageURLs     []string
	RCRFromSeller *float64
}

// EditDataset 编辑自己发布的数据集元数据（名称 / 价格 / 标签 / 说明 / 封面 / 分佣）。
// 与站点编辑页一致：文件后缀与数据文件本身不可改；保存后状态变「待审核」。
func (s *Service) EditDataset(datasetID int, args EditDatasetArgs) (string, error) {
	if datasetID <= 0 {
		return "", fmt.Errorf("datasetId 必须是正整数（先用 my_datasets 查到要编辑的数据集 ID）")
	}
	if args.DatasetName == nil && args.Price == nil && args.Tag == nil &&
		args.Description == nil && args.ImageURLs == nil && args.RCRFromSeller == nil {
		return "", fmt.Errorf("没有任何要修改的字段（datasetName / price / tag / description / imageUrls / rcrFromSeller 至少给一个）")
	}
	if args.DatasetName != nil && strings.TrimSpace(*args.DatasetName) == "" {
		return "", fmt.Errorf("datasetName 不能改成空串；不改名就别传这个字段")
	}
	if args.Price != nil {
		// 站点表单最小 0.1 元；0 也不合理（免费数据走另外的模式）。
		if *args.Price < 0.1 {
			return "", fmt.Errorf("price 最小 0.1 元（站点同规则），收到 %v", *args.Price)
		}
	}
	if args.Tag != nil {
		norm := publish.NormalizeTags(*args.Tag)
		if len(norm) > publish.MaxTagsLength {
			return "", fmt.Errorf("标签总长度 %d 超过平台上限 %d 字符，请减少标签", len(norm), publish.MaxTagsLength)
		}
		args.Tag = &norm
	}
	if args.Description != nil && *args.Description == "" {
		return "", fmt.Errorf("description 不能改成空串；不改说明就别传这个字段")
	}
	if args.DescFormat != nil {
		f := strings.ToLower(strings.TrimSpace(*args.DescFormat))
		if f != "html" && f != "markdown" {
			return "", fmt.Errorf("descFormat 只支持 html / markdown，收到 %q", *args.DescFormat)
		}
		args.DescFormat = &f
	}
	for i, u := range args.ImageURLs {
		u = strings.TrimSpace(u)
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			return "", fmt.Errorf("第 %d 张封面不是 URL（%q）；本地图片请先走发布流程的上传，或提供 https 图片地址", i+1, u)
		}
		args.ImageURLs[i] = u
	}
	if args.RCRFromSeller != nil {
		if *args.RCRFromSeller < 0 || *args.RCRFromSeller > 90 {
			return "", fmt.Errorf("rcrFromSeller 取值范围 0~90（站点同规则），收到 %v", *args.RCRFromSeller)
		}
	}

	all := s.cookies()
	if len(all) == 0 {
		return "", fmt.Errorf("未登录")
	}
	client := dianshu.NewAPIClient(all)
	err := client.EditDataset(context.Background(), datasetID, dianshu.DatasetEdit{
		DatasetName:   args.DatasetName,
		Price:         args.Price,
		Tag:           args.Tag,
		Description:   args.Description,
		DescFormat:    args.DescFormat,
		ImageURLs:     args.ImageURLs,
		RCRFromSeller: args.RCRFromSeller,
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("✅ 已提交编辑：数据集 %d（状态变为「待审核」，审核通过后按新信息上架）。"+
		"注意：编辑不会重传数据文件，文件后缀 pattern 也不可改；需要换文件请重新发布。", datasetID), nil
}
