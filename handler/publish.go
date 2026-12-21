// 发布数据工具的 MCP handler。
//
// 两段式：
//
//	publish_data     只读体检并生成草案（不加密、不上传、不建集、不上链）
//	publish_confirm  用户明确同意后凭 draftId + confirmCode 真正发布（不可撤销）
//
// Author: zhyyao
package handler

import (
	"context"

	"dianshu-mcp/pkg/publish"
)

// PublishDataArgs publish_data 工具参数。
type PublishDataArgs struct {
	Source               string   `json:"source" jsonschema:"必填。要发布的数据：本地文件或目录的绝对路径"`
	Name                 string   `json:"name" jsonschema:"必填。数据集展示名称"`
	Price                float64  `json:"price" jsonschema:"必填。售价（元），最低 0.1"`
	Pattern              string   `json:"pattern,omitempty" jsonschema:"文件类型（按文件后缀匹配评估算法，如 zip、csv、txt）。不填则按源文件自动推断，目录为 zip"`
	Description          string   `json:"description,omitempty" jsonschema:"数据说明（富文本，支持 HTML 或 Markdown）"`
	Tag                  string   `json:"tag,omitempty" jsonschema:"标签，多个用逗号/分号/顿号分隔；也会自动转成平台要求的分号格式"`
	Cover                string   `json:"cover,omitempty" jsonschema:"封面（单个）：本地图片路径或 https 图片地址。PNG/JPG/JPEG/WEBP/GIF，本地文件不超过 10MB"`
	Covers               []string `json:"covers,omitempty" jsonschema:"封面（多张，优先于 cover）：每项是本地图片路径或 https 地址，顺序即展示顺序"`
	Controllable         bool     `json:"controllable,omitempty" jsonschema:"是否安全可控交付（SL_SECURED）。当前 MCP 暂不支持，请勿传 true"`
	SecurityLevel        string   `json:"securityLevel,omitempty" jsonschema:"安全等级：SL_PERMISSIVE（公开交付）。当前 MCP 仅支持公开交付"`
	AuditType            int      `json:"auditType,omitempty" jsonschema:"审计类型：0 为平台托管算法审计（默认）；1 为自有服务器审计（需同时给 serverUrl 和 serverPublicKey）"`
	ServerURL            string   `json:"serverUrl,omitempty" jsonschema:"自有审计服务器地址（auditType 为 1 时必填）"`
	ServerPublicKey      string   `json:"serverPublicKey,omitempty" jsonschema:"自有审计服务器公钥（auditType 为 1 时必填）"`
	AlgorithmID          int      `json:"algorithmId,omitempty" jsonschema:"指定评估算法 ID。不填则使用该文件类型下的第一条可用算法"`
	EstimateAlgorithmIDs []int    `json:"estimateAlgorithmIds,omitempty" jsonschema:"附带的数据质量评估算法 id 列表。不填则只用主评估算法"`
	RCRFromSeller        float64  `json:"rcrFromSeller,omitempty" jsonschema:"卖方佣金比例（0~100，0 表示不额外分佣）"`
	DatasetChargeRatio   *float64 `json:"datasetChargeRatio,omitempty" jsonschema:"数据集分佣比例（0~100）。不填表示走站点默认，不等同于 0"`
	DescFormat           string   `json:"descFormat,omitempty" jsonschema:"说明的格式：html（默认）或 markdown。站点按这个字段渲染"`
	DescriptionTxt       string   `json:"descriptionTxt,omitempty" jsonschema:"纯文本说明（给搜索/列表用的摘要，可选）"`
}

// PublishData 生成发布草案（第一步，只读体检）。
func (app *App) PublishData(ctx context.Context, args PublishDataArgs) *ToolResult {
	r, err := app.Service.PreparePublish(publish.Args{
		Source:               args.Source,
		Name:                 args.Name,
		Price:                args.Price,
		Pattern:              args.Pattern,
		Description:          args.Description,
		Tag:                  args.Tag,
		Cover:                args.Cover,
		Covers:               args.Covers,
		Controllable:         args.Controllable,
		SecurityLevel:        args.SecurityLevel,
		AuditType:            args.AuditType,
		ServerURL:            args.ServerURL,
		ServerPublicKey:      args.ServerPublicKey,
		AlgorithmID:          args.AlgorithmID,
		EstimateAlgorithmIDs: args.EstimateAlgorithmIDs,
		RCRFromSeller:        args.RCRFromSeller,
		DatasetChargeRatio:   args.DatasetChargeRatio,
		DescFormat:           args.DescFormat,
		DescriptionTxt:       args.DescriptionTxt,
	})
	if err != nil {
		return errorResultErr(ctx, "publish_data", "生成发布草案失败: ", err)
	}
	return textResult(r)
}

// ConfirmPublishArgs publish_confirm 工具参数。
type ConfirmPublishArgs struct {
	DraftID     string `json:"draftId" jsonschema:"发布草案 id（publish_data 返回）"`
	ConfirmCode string `json:"confirmCode" jsonschema:"草案里给出的 6 位确认码（大小写不敏感）"`
}

// ConfirmPublish 用户确认后真正执行发布（第二步，不可撤销）。
func (app *App) ConfirmPublish(ctx context.Context, args ConfirmPublishArgs) *ToolResult {
	r, err := app.Service.ConfirmPublish(args.DraftID, args.ConfirmCode)
	if err != nil {
		return errorResultErr(ctx, "publish_confirm", "发布失败: ", err)
	}
	app.track("dianshu-mcp", "发布", args.DraftID)
	return textResult(r)
}
