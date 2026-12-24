// 数据集上下架：状态标签 + 上架/下架接口。
//
// 状态枚举与站点 datasetStatus 对齐（与 dsh-dianshu-market 插件一致）：
// 1 已上架 / 2 已下架 / 3 待审核 / 4 审核不通过。
//
// Author: zhyyao
package dianshu

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
)

// 数据集上下架状态（与站点 datasetStatus 对齐）。
const (
	DatasetStatusOnSale   = 1 // 已上架：市场上可见、可购买
	DatasetStatusOffline  = 2 // 已下架：卖家主动下架，可重新上架
	DatasetStatusPending  = 3 // 待审核：新发布 / 重新上架后等待平台审核
	DatasetStatusRejected = 4 // 审核不通过：可修改后重新提交
)

// DatasetStatusLabel 返回上下架状态的中文标签。
// 未知值原样展示（「未知(5)」），避免吞掉站点新增状态的线索。
func DatasetStatusLabel(status int) string {
	switch status {
	case DatasetStatusOnSale:
		return "已上架"
	case DatasetStatusOffline:
		return "已下架"
	case DatasetStatusPending:
		return "待审核"
	case DatasetStatusRejected:
		return "审核不通过"
	}
	if status == 0 {
		return "未标注"
	}
	return fmt.Sprintf("未知(%d)", status)
}

// CanOfflineDataset 判断当前状态能否下架：只有「已上架」才有意义。
func CanOfflineDataset(status int) bool {
	return status == DatasetStatusOnSale
}

// CanRelistDataset 判断当前状态能否重新上架：已下架、审核不通过可以。
func CanRelistDataset(status int) bool {
	return status == DatasetStatusOffline || status == DatasetStatusRejected
}

// SetDatasetListing 上架、下架或删除自己发布的数据集。
// action：offline 下架（立即生效）；online 重新上架（先取详情再 save，状态变「待审核」）；
// delete 删除（不可逆，站点仅允许对已下架/审核不通过的数据操作）。
// v1.1.0-dataset_listing 增加 delete。
func (c *APIClient) SetDatasetListing(ctx context.Context, datasetID int, action string) error {
	switch action {
	case "offline":
		return c.delistDataset(ctx, datasetID)
	case "online":
		return c.relistDataset(ctx, datasetID)
	case "delete":
		return c.deleteDataset(ctx, datasetID)
	default:
		return fmt.Errorf("未知操作：%s（只支持 offline / online / delete）", action)
	}
}

// CanDeleteDataset 判断当前状态能否删除：已上架需先下架；审核中不可删。
// 站点「我的数据」页只对已下架（status=2）显示删除按钮；审核不通过同样允许删。
func CanDeleteDataset(status int) bool {
	return status == DatasetStatusOffline || status == DatasetStatusRejected
}

// deleteDataset 删除数据集：先查状态拦掉「还挂在架上」和「审核中」，再调站点删除接口。
func (c *APIClient) deleteDataset(ctx context.Context, datasetID int) error {
	detail, err := c.getMyDatasetDetail(ctx, datasetID)
	if err != nil {
		return err
	}
	// 老数据缺 datasetStatus（=0）时不拦，交给服务端判定（与 delist 一致）。
	if detail.DatasetStatus != 0 && !CanDeleteDataset(detail.DatasetStatus) {
		if detail.DatasetStatus == DatasetStatusOnSale {
			return fmt.Errorf("数据集仍在架上，请先下架（action=offline）再删除")
		}
		if detail.DatasetStatus == DatasetStatusPending {
			return fmt.Errorf("数据集正在审核中，不能删除；请等审核结束")
		}
		return fmt.Errorf("当前状态不能删除：%s", DatasetStatusLabel(detail.DatasetStatus))
	}
	return c.postDatasetAction(ctx, "/system/dataset/deleteDataset", map[string]interface{}{"datasetId": datasetID})
}

// getMyDatasetDetail 取「我的数据集」详情（上下架前判断状态用）。
func (c *APIClient) getMyDatasetDetail(ctx context.Context, datasetID int) (*DatasetDetail, error) {
	resp, err := c.doRequest(ctx, "POST", "/system/dataset/datasetDetail", map[string]interface{}{"datasetId": datasetID})
	if err != nil {
		return nil, fmt.Errorf("查询数据集详情失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("查询数据集详情失败: 读取响应失败: %w", err)
	}
	var result struct {
		ResultCode int            `json:"resultCode"`
		ResultDesc string         `json:"resultDesc"`
		Data       *DatasetDetail `json:"data"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("查询数据集详情失败: 响应不是合法 JSON")
	}
	if result.ResultCode != 100 {
		return nil, fmt.Errorf("查询数据集详情失败: %s", result.ResultDesc)
	}
	if result.Data == nil {
		return nil, fmt.Errorf("查询数据集详情失败: 返回为空")
	}
	return result.Data, nil
}

// delistDataset 下架：先看状态，已下架/审核中给出明确提示，再做无谓请求。
func (c *APIClient) delistDataset(ctx context.Context, datasetID int) error {
	detail, err := c.getMyDatasetDetail(ctx, datasetID)
	if err != nil {
		return err
	}
	// 老数据缺 datasetStatus 时不拦，交给服务端判定。
	if detail.DatasetStatus != 0 {
		switch detail.DatasetStatus {
		case DatasetStatusOffline:
			return fmt.Errorf("数据集已是下架状态，无需重复下架")
		case DatasetStatusPending:
			return fmt.Errorf("数据集正在审核中，不能下架；请等审核结束")
		}
		if !CanOfflineDataset(detail.DatasetStatus) {
			return fmt.Errorf("当前状态不能下架：%s", DatasetStatusLabel(detail.DatasetStatus))
		}
	}
	return c.postDatasetAction(ctx, "/system/dataset/delist", map[string]interface{}{"datasetId": datasetID})
}

// relistDataset 重新上架：站点做法是先取详情、再 /dataset/new/save 带 id 重新提交。
// 保存后状态变「待审核」，审核通过后自动上架，不是立即恢复。
func (c *APIClient) relistDataset(ctx context.Context, datasetID int) error {
	detail, err := c.getMyDatasetDetail(ctx, datasetID)
	if err != nil {
		return err
	}
	if !CanRelistDataset(detail.DatasetStatus) {
		switch detail.DatasetStatus {
		case DatasetStatusOnSale:
			return fmt.Errorf("数据集已是上架状态，无需重复上架")
		case DatasetStatusPending:
			return fmt.Errorf("数据集正在审核中，请等待审核结果")
		}
		return fmt.Errorf("当前状态不支持上架：%s", DatasetStatusLabel(detail.DatasetStatus))
	}
	id := detail.ID
	if id == 0 {
		id = datasetID
	}
	auditType := 0
	if detail.AuditType == 1 {
		auditType = 1
	}
	body := map[string]interface{}{
		"id":            id,
		"datasetName":   detail.DatasetName,
		"price":         detail.Price,
		"pattern":       detail.Pattern,
		"datasetSize":   detail.DatasetSize,
		"description":   detail.Description,
		"rcrFromSeller": detail.RCRFromSeller,
		"auditType":     auditType,
	}
	// rcrFromSeller 为 null/缺失时不要下发 0，避免把未设置的分佣覆盖成 0。
	if detail.RCRFromSeller == nil {
		delete(body, "rcrFromSeller")
	}
	return c.postDatasetAction(ctx, "/dataset/new/save", body)
}

// postDatasetAction 提交上下架写请求：只看 resultCode。
func (c *APIClient) postDatasetAction(ctx context.Context, path string, body map[string]interface{}) error {
	resp, err := c.doRequest(ctx, "POST", path, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("读取响应失败: %w", err)
	}
	var result struct {
		ResultCode int    `json:"resultCode"`
		ResultDesc string `json:"resultDesc"`
		Message    string `json:"message"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return fmt.Errorf("响应不是合法 JSON")
	}
	if result.ResultCode != 100 {
		reason := result.ResultDesc
		if reason == "" {
			reason = result.Message
		}
		if reason == "" {
			reason = fmt.Sprintf("resultCode=%d", result.ResultCode)
		}
		return fmt.Errorf("%s", reason)
	}
	return nil
}
