// 数据集上下架：service 层接线与成功文案。
//
// Author: zhyyao
package service

import (
	"context"
	"fmt"
	"strings"

	"dianshu-mcp/dianshu"
)

// SetDatasetListing 上架 / 下架自己发布的数据集。
// action=offline：立即下架，市场不可见；action=online：重新提交审核，审核通过后才恢复上架。
func (s *Service) SetDatasetListing(datasetID int, action string) (string, error) {
	if datasetID <= 0 {
		return "", fmt.Errorf("datasetId 必须是正整数（先用 my_datasets 查到要操作的数据集 ID）")
	}
	action = strings.TrimSpace(action)
	if action != "offline" && action != "online" {
		return "", fmt.Errorf("未知操作：%s（只支持 offline / online）", action)
	}
	all := s.cookies()
	if len(all) == 0 {
		return "", fmt.Errorf("未登录")
	}
	client := dianshu.NewAPIClient(all)
	if err := client.SetDatasetListing(context.Background(), datasetID, action); err != nil {
		return "", err
	}
	if action == "offline" {
		return fmt.Sprintf("✅ 已下架数据集 %d（立即生效，市场已不可见）。之后可用 action=\"online\" 重新上架。", datasetID), nil
	}
	return fmt.Sprintf("✅ 已提交重新上架：数据集 %d（状态变为「待审核」，审核通过后自动上架）。", datasetID), nil
}
