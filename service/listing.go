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

// SetDatasetListing 上架 / 下架 / 删除自己发布的数据集。
// action=offline：立即下架，市场不可见；action=online：重新提交审核，审核通过后才恢复上架；
// action=delete：删除数据集（不可逆，仅已下架 / 审核不通过的数据可删）。
// v1.1.0-dataset_listing 增加 delete。
func (s *Service) SetDatasetListing(datasetID int, action string) (string, error) {
	if datasetID <= 0 {
		return "", fmt.Errorf("datasetId 必须是正整数（先用 my_datasets 查到要操作的数据集 ID）")
	}
	action = strings.TrimSpace(action)
	if action != "offline" && action != "online" && action != "delete" {
		return "", fmt.Errorf("未知操作：%s（只支持 offline / online / delete）", action)
	}
	all := s.cookies()
	if len(all) == 0 {
		return "", fmt.Errorf("未登录")
	}
	client := dianshu.NewAPIClient(all)
	if err := client.SetDatasetListing(context.Background(), datasetID, action); err != nil {
		return "", err
	}
	switch action {
	case "offline":
		return fmt.Sprintf("✅ 已下架数据集 %d（立即生效，市场已不可见）。之后可用 action=\"online\" 重新上架，或用 action=\"delete\" 删除。", datasetID), nil
	case "delete":
		return fmt.Sprintf("✅ 已删除数据集 %d（不可逆：市场与我的数据里都不再展示，已购用户的订单不受影响）。", datasetID), nil
	}
	return fmt.Sprintf("✅ 已提交重新上架：数据集 %d（状态变为「待审核」，审核通过后自动上架）。", datasetID), nil
}
