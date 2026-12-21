// 发布链路编排。
//
// 两段式：
//
//	Prepare  只读体检，不加密/不上传/不建集/不上链，产出草案 + 确认码
//	Confirm  用户明确同意后，凭草案 id + 确认码真正执行
//
// 参考实现：dsh-dianshu-market/lib/publish.js。
//
// Author: zhyyao
package publish

import (
	"archive/zip"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/accounts/keystore"
	ethcrypto "github.com/ethereum/go-ethereum/crypto"

	"dianshu-mcp/pkg/chain"
	"dianshu-mcp/pkg/crypto"
	"dianshu-mcp/pkg/kms"
)

const maxCoverBytes = 10 * 1024 * 1024

var validCoverExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true,
}

// ── 参数与辅助校验 ─────────────────────────────────────────

func isHTTPURL(s string) bool {
	l := strings.ToLower(s)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

// inferPattern 从文件后缀推断 pattern（站点按后缀匹配评估算法）。
func inferPattern(filePath string) string {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(filePath)), ".")
	if ext == "" {
		return "download"
	}
	return ext
}

// normalizeDescFormat 说明格式：仅 markdown / html，默认 html。
func normalizeDescFormat(v string) string {
	if strings.EqualFold(strings.TrimSpace(v), "markdown") {
		return "markdown"
	}
	return "html"
}

// isControllable 是否要求安全可控交付（SL_SECURED / SL_ADJUSTING）。
func isControllable(args Args) bool {
	if args.Controllable {
		return true
	}
	lvl := strings.ToUpper(strings.TrimSpace(args.SecurityLevel))
	return lvl == "SL_SECURED" || lvl == "SL_ADJUSTING"
}

// validateArgs 校验双方共同的入参约束（Prepare 与 Publish 都调用）。
func validateArgs(args *Args) error {
	args.Source = strings.TrimSpace(args.Source)
	if args.Source == "" {
		return fmt.Errorf("source 不能为空：请提供本地文件或目录的绝对路径")
	}
	if _, err := os.Stat(args.Source); err != nil {
		return fmt.Errorf("source 不存在或无法访问：%s", args.Source)
	}
	args.Name = strings.TrimSpace(args.Name)
	if args.Name == "" {
		return fmt.Errorf("name 不能为空：请提供数据集名称")
	}
	if math.IsNaN(args.Price) || math.IsInf(args.Price, 0) || args.Price < MinPrice {
		return fmt.Errorf("price 最低 %g 元（单位：元）", MinPrice)
	}
	if args.RCRFromSeller < 0 || args.RCRFromSeller > 100 {
		return fmt.Errorf("rcrFromSeller 需在 0~100 之间")
	}
	if args.DatasetChargeRatio != nil && (*args.DatasetChargeRatio < 0 || *args.DatasetChargeRatio > 100) {
		return fmt.Errorf("datasetChargeRatio 需在 0~100 之间")
	}
	if args.AuditType == 1 {
		if strings.TrimSpace(args.ServerURL) == "" || strings.TrimSpace(args.ServerPublicKey) == "" {
			return fmt.Errorf("自有服务器审计（auditType=1）需要同时提供 serverUrl 与 serverPublicKey")
		}
	}
	if isControllable(*args) {
		return fmt.Errorf("当前版本暂不支持安全可控发布（SL_SECURED），请使用 dsh-dianshu-market 插件，或关闭 controllable 后重试")
	}
	// 只认 0=平台审计、1=自有服务器审计两种；其余值按平台默认处理。
	if args.AuditType != 1 {
		args.AuditType = 0
	}
	args.DescFormat = normalizeDescFormat(args.DescFormat)
	args.Pattern = strings.TrimSpace(args.Pattern)
	args.Tag = normalizeTags(args.Tag)
	if len(args.Tag) > MaxTagsLength {
		return fmt.Errorf("标签总长度 %d 超过平台上限 %d 字符，请减少标签", len(args.Tag), MaxTagsLength)
	}
	return nil
}

// resolveCoverItems 规范化封面列表（URL 或本地图片），并做类型/大小校验。
func resolveCoverItems(args Args) ([]CoverItem, error) {
	raw := args.Covers
	if len(raw) == 0 && strings.TrimSpace(args.Cover) != "" {
		raw = []string{args.Cover}
	}
	var items []CoverItem
	for _, c := range raw {
		v := strings.TrimSpace(c)
		if v == "" {
			continue
		}
		if isHTTPURL(v) {
			items = append(items, CoverItem{Kind: "url", Value: v})
			continue
		}
		st, err := os.Stat(v)
		if err != nil {
			return nil, fmt.Errorf("封面文件不存在：%s", v)
		}
		if !st.Mode().IsRegular() {
			return nil, fmt.Errorf("封面必须是普通文件：%s", v)
		}
		if !validCoverExts[strings.ToLower(filepath.Ext(v))] {
			return nil, fmt.Errorf("封面只支持 png/jpg/jpeg/webp/gif 格式：%s", v)
		}
		if st.Size() > maxCoverBytes {
			return nil, fmt.Errorf("封面文件过大（%d 字节）：%s（上限 10MB）", st.Size(), v)
		}
		items = append(items, CoverItem{Kind: "file", Value: v, Bytes: st.Size()})
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("缺少封面：数据集至少需要一张封面（cover 或 covers，本地图片路径或 https 地址）")
	}
	return items, nil
}

// ── 用户密钥 ──────────────────────────────────────────────

// ResolveUserKeys 通过 KMS 解 keystore 得到用户私钥，并取得 128 位裸公钥。
func ResolveUserKeys(ctx context.Context, deps Deps) (*UserKeys, error) {
	if deps.GetUserInfo == nil {
		return nil, fmt.Errorf("内部错误：未配置 GetUserInfo")
	}
	info, err := deps.GetUserInfo(ctx)
	if err != nil {
		return nil, fmt.Errorf("获取用户信息失败: %w", err)
	}
	if info == nil {
		return nil, fmt.Errorf("获取用户信息失败：响应为空")
	}
	if strings.TrimSpace(info.PrivateKey) == "" {
		return nil, fmt.Errorf("用户 keystore 为空：请先在典枢网站完成钱包初始化")
	}
	if strings.TrimSpace(info.UserID) == "" {
		return nil, fmt.Errorf("用户信息缺少 userNo")
	}
	clientToken, err := kms.Login(deps.Token)
	if err != nil {
		return nil, fmt.Errorf("KMS 登录失败: %w", err)
	}
	authPassword, err := kms.GetAuthPassword(info.UserID, clientToken)
	if err != nil {
		return nil, fmt.Errorf("获取授权密码失败: %w", err)
	}
	key, err := keystore.DecryptKey([]byte(info.PrivateKey), authPassword)
	if err != nil {
		return nil, fmt.Errorf("解密 keystore 失败: %w", err)
	}
	privateKey := hex.EncodeToString(ethcrypto.FromECDSA(key.PrivateKey))
	publicKey := barePkey(info.PublicKey)
	if publicKey == "" {
		publicKey, err = crypto.PublicKeyFromPrivate(privateKey)
		if err != nil {
			return nil, fmt.Errorf("按私钥推导公钥失败: %w", err)
		}
		publicKey = barePkey(publicKey)
	}
	if !hex128Re.MatchString(publicKey) {
		return nil, fmt.Errorf("用户公钥格式异常（长度 %d）：请到典枢网站检查钱包状态，或重新登录后再试", len(publicKey))
	}
	return &UserKeys{PrivateKey: privateKey, PublicKey: publicKey, UserNo: strings.TrimSpace(info.UserID)}, nil
}

// ── 源快照与打包 ───────────────────────────────────────────

// zipDirectory 把目录打成临时 zip（仅普通文件，相对路径用 /）。
func zipDirectory(dir string) (zipPath string, cleanup func(), err error) {
	tmpDir, err := os.MkdirTemp("", "dianshu-publish-")
	if err != nil {
		return "", nil, fmt.Errorf("创建临时目录失败: %w", err)
	}
	cleanup = func() { _ = os.RemoveAll(tmpDir) }
	base := filepath.Base(filepath.Clean(dir))
	zipPath = filepath.Join(tmpDir, base+".zip")
	f, err := os.Create(zipPath)
	if err != nil {
		cleanup()
		return "", nil, fmt.Errorf("创建 zip 文件失败: %w", err)
	}
	zw := zip.NewWriter(f)
	walkErr := filepath.WalkDir(dir, func(p string, d os.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("源目录里包含符号链接：%s（请先移走或换成实体文件再发布）", p)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		rel, rerr := filepath.Rel(dir, p)
		if rerr != nil {
			return rerr
		}
		header, herr := zip.FileInfoHeader(info)
		if herr != nil {
			return herr
		}
		header.Name = filepath.ToSlash(rel)
		header.Method = zip.Deflate
		w, cerr := zw.CreateHeader(header)
		if cerr != nil {
			return cerr
		}
		rf, oerr := os.Open(p)
		if oerr != nil {
			return oerr
		}
		_, cpErr := io.Copy(w, rf)
		_ = rf.Close()
		return cpErr
	})
	closeErr := zw.Close()
	fileErr := f.Close()
	if walkErr != nil {
		cleanup()
		return "", nil, walkErr
	}
	if closeErr != nil {
		cleanup()
		return "", nil, closeErr
	}
	if fileErr != nil {
		cleanup()
		return "", nil, fileErr
	}
	return zipPath, cleanup, nil
}

// ── Prepare：只读体检，产出草案 ─────────────────────────────

// Prepare 生成发布草案。只读：不加密、不上传、不建集、不上链。
func Prepare(deps Deps, rawArgs Args) (*PrepareResult, error) {
	ctx := context.Background()
	args := rawArgs
	if err := validateArgs(&args); err != nil {
		return nil, err
	}

	st, err := os.Stat(args.Source)
	if err != nil {
		return nil, fmt.Errorf("source 不存在或无法访问：%s", args.Source)
	}
	isDir := st.IsDir()
	if args.Pattern == "" {
		if isDir {
			args.Pattern = "zip"
		} else {
			args.Pattern = inferPattern(args.Source)
		}
	}

	covers, err := resolveCoverItems(args)
	if err != nil {
		return nil, err
	}
	coverValues := make([]string, 0, len(covers))
	for _, c := range covers {
		coverValues = append(coverValues, c.Value)
	}

	// 用户信息：只读，用于确认钱包已初始化。
	info, err := deps.GetUserInfo(ctx)
	if err != nil {
		return nil, fmt.Errorf("获取用户信息失败: %w", err)
	}
	if info == nil || strings.TrimSpace(info.PrivateKey) == "" {
		return nil, fmt.Errorf("用户 keystore 为空：请先在典枢网站完成钱包初始化")
	}
	if strings.TrimSpace(info.UserID) == "" {
		return nil, fmt.Errorf("用户信息缺少 userNo")
	}

	api := NewAPIClient(deps.APIBase, deps.SiteBase, deps.Token)
	customServer := args.AuditType == 1

	// 典公钥（PKEY）：自有服务器公钥 → 入参 pkey → 托管算法第一条。
	pkeySource := ""
	pkey := ""
	if customServer {
		pkey = barePkey(args.ServerPublicKey)
		pkeySource = "自有服务器公钥"
	} else if v := barePkey(args.PKey); v != "" {
		pkey = v
		pkeySource = "入参 pkey"
	} else {
		list, lerr := api.GetAlgorithmList(ctx)
		if lerr != nil {
			return nil, lerr
		}
		if len(list) > 0 {
			pkey = barePkey(list[0].PublicKey)
		}
		pkeySource = "托管算法列表第一条"
	}
	if !hex128Re.MatchString(pkey) {
		return nil, fmt.Errorf("典公钥格式异常（长度 %d）：请检查 pkey 或托管算法配置", len(pkey))
	}

	// 评估算法：按文件后缀 + 公开交付。
	rawAlgs, err := api.GetAssessmentAlgorithm(ctx, args.Pattern, "SL_PERMISSIVE")
	if err != nil {
		return nil, err
	}
	var usable []Algorithm
	for _, a := range rawAlgs {
		if a.Usable() {
			usable = append(usable, a)
		}
	}
	if len(usable) == 0 {
		return nil, fmt.Errorf("没有可用的评估算法（pattern=%s），请检查文件类型", args.Pattern)
	}
	var picked *Algorithm
	if args.AlgorithmID > 0 {
		for i := range usable {
			if usable[i].ID == args.AlgorithmID {
				picked = &usable[i]
				break
			}
		}
		if picked == nil {
			return nil, fmt.Errorf("评估算法 %d 不可用（pattern=%s），请重新选择", args.AlgorithmID, args.Pattern)
		}
	} else {
		picked = &usable[0]
	}

	// 主审计参数用的算法 hash 固定取 download 的第一条，取不到再退回入选算法。
	mainAlgorithmHash := picked.Hash
	if dl, derr := api.GetAssessmentAlgorithm(ctx, "download", ""); derr == nil && len(dl) > 0 && dl[0].Hash != "" {
		mainAlgorithmHash = dl[0].Hash
	}

	// 可选的评估算法子集；不传则默认 [picked]。
	var estAlgs []Algorithm
	seenEst := map[int]bool{}
	for _, id := range args.EstimateAlgorithmIDs {
		if seenEst[id] {
			continue
		}
		var hit *Algorithm
		for i := range usable {
			if usable[i].ID == id {
				hit = &usable[i]
				break
			}
		}
		if hit == nil {
			return nil, fmt.Errorf("评估算法 %d 不可用（pattern=%s），请重新选择", id, args.Pattern)
		}
		seenEst[id] = true
		estAlgs = append(estAlgs, *hit)
	}
	if len(estAlgs) == 0 {
		estAlgs = []Algorithm{*picked}
	}
	estIDs := make([]int, 0, len(estAlgs))
	for _, a := range estAlgs {
		estIDs = append(estIDs, a.ID)
	}

	snap, err := SnapshotSource(args.Source)
	if err != nil {
		return nil, err
	}
	sealedEstimate := EstimateSealedSize(snap.Bytes)

	now := time.Now().UnixMilli()
	confirmCode := GenerateConfirmCode()
	draft := &Draft{
		Version:             1,
		DraftID:             GenerateDraftID(),
		CodeHash:            HashCode(confirmCode),
		CreatedAt:           now,
		ExpiresAt:           now + DraftTTLMillis,
		Source:              args.Source,
		SourceType:          snap.SourceType,
		FileCount:           snap.FileCount,
		PlainBytes:          snap.Bytes,
		SealedBytesEstimate: sealedEstimate,
		SnapshotDigest:      snap.Digest,
		CoversDigest:        FingerprintCovers(covers),
		CoverItems:          covers,
		AlgorithmName:       picked.DisplayName(),
		PKeySource:          pkeySource,
	}

	// 冻结审过的一切：执行阶段不再重新挑选算法/公钥/封面。
	frozen := args
	frozen.Source = args.Source
	frozen.Pattern = args.Pattern
	frozen.PKey = pkey
	frozen.AlgorithmID = picked.ID
	frozen.AlgorithmHash = mainAlgorithmHash
	frozen.AlgorithmName = picked.DisplayName()
	frozen.PKeySource = pkeySource
	frozen.EstimateAlgorithmIDs = estIDs
	frozen.Covers = coverValues
	frozen.ExpectDigest = snap.Digest
	frozen.DescFormat = normalizeDescFormat(args.DescFormat)
	draft.Args = frozen

	if _, err := SaveDraft(deps.OutputDir, draft); err != nil {
		return nil, err
	}
	return &PrepareResult{
		Draft:       draft,
		ConfirmCode: confirmCode,
		EnvAPI:      deps.APIBase,
		EnvDOS:      deps.DOSBase,
	}, nil
}

// assertDraftUnchanged 确认时校验源数据与封面在草案生成之后没有变过。
func assertDraftUnchanged(d *Draft) error {
	snap, err := SnapshotSource(d.Source)
	if err != nil {
		return err
	}
	if snap.Digest != d.SnapshotDigest {
		return fmt.Errorf("源数据在生成草案后发生了变化（文件内容/大小/修改时间不同），请重新生成草案并重新审核后再发布")
	}
	if d.CoversDigest != "" && FingerprintCovers(d.CoverItems) != d.CoversDigest {
		return fmt.Errorf("封面在生成草案后发生了变化，请重新生成草案并重新审核后再发布")
	}
	return nil
}

// ── Confirm：确认后真正执行 ─────────────────────────────────

// Confirm 凭草案 id + 确认码执行发布。
// 顺序：加载 → 校验未改 → 解密钥（先验后烧）→ 原子占用草案 → 再校验 → 发布。
func Confirm(deps Deps, draftID, confirmCode string) (*Result, error) {
	ctx := context.Background()
	draftID = strings.ToLower(strings.TrimSpace(draftID))
	confirmCode = strings.TrimSpace(confirmCode)

	peek, _, err := LoadDraft(deps.OutputDir, draftID)
	if err != nil {
		return nil, err
	}
	if err := assertDraftUnchanged(peek); err != nil {
		return nil, err
	}
	// 先验后烧：KMS / keystore / 公钥这些校验放在核销草案之前，避免草案被烧成 .running 后无法重试。
	if _, err := ResolveUserKeys(ctx, deps); err != nil {
		return nil, err
	}
	draft, err := ClaimDraft(deps.OutputDir, draftID, confirmCode)
	if err != nil {
		return nil, err
	}
	if err := assertDraftUnchanged(draft); err != nil {
		return nil, err
	}

	result, err := publishData(ctx, deps, &draft.Args)
	if err != nil {
		// 失败时故意保留 .running：那一次执行可能已经建了数据集，不允许重放同一草案。
		return nil, err
	}
	DiscardRunning(deps.OutputDir, draftID)
	return result, nil
}

// publishData 真正发布：seal → 自检 → 上传 → 建集 → 上链确认。
func publishData(ctx context.Context, deps Deps, args *Args) (*Result, error) {
	if err := validateArgs(args); err != nil {
		return nil, err
	}
	inputPath := args.Source

	// step0：目录先打 zip；打包后再快照一次源，确认打包期间没有被改过。
	if st, err := os.Stat(inputPath); err != nil {
		return nil, fmt.Errorf("source 不存在或无法访问：%s", inputPath)
	} else if st.IsDir() {
		zipPath, cleanup, zerr := zipDirectory(inputPath)
		if zerr != nil {
			return nil, fmt.Errorf("打包源目录失败: %w", zerr)
		}
		defer cleanup()
		inputPath = zipPath
		if args.ExpectDigest != "" {
			snap, serr := SnapshotSource(args.Source)
			if serr != nil {
				return nil, serr
			}
			if snap.Digest != args.ExpectDigest {
				return nil, fmt.Errorf("源数据在打包过程中发生了变化，本次不发布（请重新生成草案并审核）")
			}
		}
	}
	plainSt, err := os.Stat(inputPath)
	if err != nil {
		return nil, fmt.Errorf("读取待发布文件失败: %w", err)
	}
	plainSize := plainSt.Size()
	if plainSize == 0 {
		return nil, fmt.Errorf("源文件为空，无法发布 / empty file")
	}
	if args.Pattern == "" {
		args.Pattern = inferPattern(inputPath)
	}

	// step1：用户密钥（含 KMS）。
	keys, err := ResolveUserKeys(ctx, deps)
	if err != nil {
		return nil, err
	}
	api := NewAPIClient(deps.APIBase, deps.SiteBase, deps.Token)
	customServer := args.AuditType == 1

	// step2：PKEY 与评估算法。
	pkey := ""
	if customServer {
		pkey = barePkey(args.ServerPublicKey)
	} else {
		pkey = barePkey(args.PKey)
	}
	if pkey == "" {
		list, lerr := api.GetAlgorithmList(ctx)
		if lerr != nil {
			return nil, lerr
		}
		if len(list) > 0 {
			pkey = barePkey(list[0].PublicKey)
		}
	}
	if !hex128Re.MatchString(pkey) {
		return nil, fmt.Errorf("典公钥格式异常（长度 %d）：请检查 pkey 或托管算法配置", len(pkey))
	}

	rawAlgs, err := api.GetAssessmentAlgorithm(ctx, args.Pattern, "SL_PERMISSIVE")
	if err != nil {
		return nil, err
	}
	var usable []Algorithm
	for _, a := range rawAlgs {
		if a.Usable() {
			usable = append(usable, a)
		}
	}
	var picked *Algorithm
	for i := range usable {
		if usable[i].ID == args.AlgorithmID {
			picked = &usable[i]
			break
		}
	}
	if picked == nil {
		if len(usable) == 0 {
			return nil, fmt.Errorf("没有可用的评估算法（pattern=%s），请检查文件类型", args.Pattern)
		}
		// 算法列表重排（极少见）时退回第一条，保证已冻结的草案仍可发布。
		picked = &usable[0]
	}
	mainAlgorithmHash := picked.Hash
	if dl, derr := api.GetAssessmentAlgorithm(ctx, "download", ""); derr == nil && len(dl) > 0 && dl[0].Hash != "" {
		mainAlgorithmHash = dl[0].Hash
	}

	var estAlgs []Algorithm
	seenEst := map[int]bool{}
	for _, id := range args.EstimateAlgorithmIDs {
		if seenEst[id] {
			continue
		}
		for i := range usable {
			if usable[i].ID == id {
				seenEst[id] = true
				estAlgs = append(estAlgs, usable[i])
				break
			}
		}
	}
	if len(estAlgs) == 0 {
		estAlgs = []Algorithm{*picked}
	}

	// step3：封装 + 自检。
	workDir, err := os.MkdirTemp("", "dianshu-seal-")
	if err != nil {
		return nil, fmt.Errorf("创建临时目录失败: %w", err)
	}
	defer os.RemoveAll(workDir)
	baseName := filepath.Base(inputPath)
	if ext := filepath.Ext(baseName); ext != "" {
		baseName = strings.TrimSuffix(baseName, ext)
	}
	if strings.TrimSpace(baseName) == "" {
		baseName = "dataset"
	}
	sealedPath := filepath.Join(workDir, baseName+".sealed")
	metaPath := filepath.Join(workDir, baseName+".meta.json")

	sealed, err := SealFile(inputPath, sealedPath, keys.PublicKey, keys.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("封装数据失败: %w", err)
	}
	vr, err := VerifySealedFile(sealedPath, keys.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("密封文件自检失败：%v，本次不发布（请重新生成草案并审核）", err)
	}
	if !vr.Verified {
		return nil, fmt.Errorf("密封文件自检失败：解出的滚动哈希与头部不一致（%d 字节 / %d 块），本次不发布（请重新生成草案并审核）", vr.Bytes, vr.Items)
	}
	if vr.Bytes != plainSize {
		return nil, fmt.Errorf("密封文件自检失败：解出的字节数 %d 与明文 %d 不一致，本次不发布", vr.Bytes, plainSize)
	}
	metaObj := SealedMeta{DataHash: sealed.DataHash, HashSig: sealed.HashSig, ShuPublicKey: sealed.ShuPublicKey}
	metaJSONBytes, err := json.Marshal(metaObj)
	if err != nil {
		return nil, fmt.Errorf("序列化 meta 信息失败: %w", err)
	}
	if err := os.WriteFile(metaPath, metaJSONBytes, 0o600); err != nil {
		return nil, fmt.Errorf("写入 meta 信息失败: %w", err)
	}

	audit, err := BuildAuditParam(metaObj.DataHash, metaObj.ShuPublicKey, keys.PrivateKey, pkey, mainAlgorithmHash)
	if err != nil {
		return nil, fmt.Errorf("生成审计参数失败: %w", err)
	}
	auditJSON, err := json.Marshal(audit)
	if err != nil {
		return nil, fmt.Errorf("序列化审计参数失败: %w", err)
	}
	estimateList, err := BuildEstimateAlgorithmList(estAlgs, metaObj.DataHash, metaObj.ShuPublicKey, keys.PrivateKey, pkey)
	if err != nil {
		return nil, fmt.Errorf("生成评估算法审计参数失败: %w", err)
	}

	// step5：上传 sealed / meta。
	if strings.TrimSpace(deps.DOSBase) == "" {
		return nil, fmt.Errorf("未配置 DOS 上传地址（dosUrl）")
	}
	uploader := NewDOSUploader(deps.DOSBase, deps.Token, deps.Log)
	sealedSt, err := os.Stat(sealedPath)
	if err != nil {
		return nil, fmt.Errorf("读取密封文件信息失败: %w", err)
	}
	sealedMD5, err := md5File(sealedPath)
	if err != nil {
		return nil, fmt.Errorf("计算密封文件 MD5 失败: %w", err)
	}
	metaMD5, err := md5File(metaPath)
	if err != nil {
		return nil, fmt.Errorf("计算 meta 文件 MD5 失败: %w", err)
	}
	stamp := time.Now().UnixMilli()
	sealedObjectID := BuildObjectID(keys.UserNo, baseName+".sealed", stamp)
	metaObjectID := BuildObjectID(keys.UserNo, baseName+".meta.json", stamp)
	sealedURI, _, err := uploader.UploadObject(ctx, sealedObjectID, sealedPath, sealedMD5)
	if err != nil {
		return nil, fmt.Errorf("上传密封文件失败: %w", err)
	}
	metaURI, _, err := uploader.UploadObject(ctx, metaObjectID, metaPath, metaMD5)
	if err != nil {
		return nil, fmt.Errorf("上传 meta 信息失败: %w", err)
	}

	// step6：封面上传（URL 直接用，本地文件走图床）+ 建数据集。
	coverValues := args.Covers
	if len(coverValues) == 0 && strings.TrimSpace(args.Cover) != "" {
		coverValues = []string{args.Cover}
	}
	imageList := make([]map[string]any, 0, len(coverValues))
	for _, c := range coverValues {
		v := strings.TrimSpace(c)
		if v == "" {
			continue
		}
		if !isHTTPURL(v) {
			uploaded, uerr := api.UploadFile(ctx, v)
			if uerr != nil {
				return nil, uerr
			}
			v = uploaded
		}
		imageList = append(imageList, map[string]any{"imageUrl": v, "imageOrder": len(imageList) + 1})
	}
	if len(imageList) == 0 {
		return nil, fmt.Errorf("缺少封面：数据集至少需要一张封面")
	}

	body := map[string]any{
		"datasetName":           args.Name,
		"price":                 args.Price,
		"pattern":               args.Pattern,
		"datasetSize":           sealedSt.Size(),
		"datasetActualSize":     plainSize,
		"imageList":             imageList,
		"estimateAlgorithmList": estimateList,
		"metaJson":              string(metaJSONBytes),
		"auditParam":            string(auditJSON),
		"auditType":             args.AuditType,
		"serverType":            0,
		"rcrFromSeller":         args.RCRFromSeller,
		"securityLevel":         "SL_PERMISSIVE",
		"sealedFileUri":         sealedURI,
		"metaFileUri":           metaURI,
		"sealedFileHash":        sealedMD5,
		"metaFileHash":          metaMD5,
	}
	if customServer {
		body["serverType"] = 1
		body["serverUrl"] = args.ServerURL
		body["serverPublicKey"] = args.ServerPublicKey
	}
	if args.DatasetChargeRatio != nil {
		body["datasetChargeRatio"] = *args.DatasetChargeRatio
	}
	if args.Tag != "" {
		body["tag"] = args.Tag
	}
	if args.Description != "" {
		body["description"] = args.Description
	}
	body["descFormat"] = normalizeDescFormat(args.DescFormat)
	if args.DescriptionTxt != "" {
		body["descriptionTxt"] = args.DescriptionTxt
	}

	put, err := api.PutData(ctx, body)
	if err != nil {
		return nil, err
	}

	// 建集成功之后任何失败都不能让用户「再发一次」——必须把 id/code 带出来。
	wrap := func(e error) error {
		return fmt.Errorf("%v（注意：数据集已创建且不可撤销——id=%d code=%s，请先到 %s 核对状态，不要直接重复发布）",
			e, put.DatasetID, put.DatasetCode, sitePage(deps.SiteBase, put.DatasetID))
	}

	// step7：上链确认。
	fields := chain.CreateStaticDataFields{
		Hash:      metaObj.DataHash,
		MetaJSON:  string(metaJSONBytes),
		Price:     args.Price,
		PublicKey: metaObj.ShuPublicKey,
		HashSig:   metaObj.HashSig,
	}
	txResult, err := confirmOnChain(ctx, api, fields, keys.PrivateKey, put.DatasetCode)
	if err != nil {
		return nil, wrap(err)
	}

	return &Result{
		DatasetID:         put.DatasetID,
		DatasetCode:       put.DatasetCode,
		DatasetName:       args.Name,
		DatasetSize:       sealedSt.Size(),
		DatasetActualSize: plainSize,
		SecurityLevel:     "SL_PERMISSIVE",
		SealedFileURI:     sealedURI,
		MetaFileURI:       metaURI,
		DataHash:          metaObj.DataHash,
		Transaction:       *txResult,
		URL:               sitePage(deps.SiteBase, put.DatasetID),
	}, nil
}

func sitePage(site string, datasetID int64) string {
	return strings.TrimRight(site, "/") + "/dataDetail/" + strconv.FormatInt(datasetID, 10)
}

// confirmOnChain 初始化交易 → dry-run → 重新初始化 → 签名 → 发送 → 轮询。
// dry-run 会消耗 nonce，所以发交易前必须重新拿一次 init 参数。
func confirmOnChain(ctx context.Context, api *APIClient, fields chain.CreateStaticDataFields, privateKey, datasetCode string) (*ChainResult, error) {
	init, err := api.InitDataTransaction(ctx)
	if err != nil {
		return nil, err
	}
	dry, err := chain.BuildCreateStaticDataDryRun(init, fields)
	if err != nil {
		return nil, fmt.Errorf("构造链上交易失败: %w", err)
	}
	if err := api.DryRunDataTransaction(ctx, dry); err != nil {
		return nil, err
	}
	init, err = api.InitDataTransaction(ctx)
	if err != nil {
		return nil, err
	}
	signed, err := chain.SignCreateStaticDataTx(init, fields, privateKey)
	if err != nil {
		return nil, err
	}
	sent, err := api.SendDataTransaction(ctx, datasetCode, signed)
	if err != nil {
		return nil, err
	}
	txHash := ""
	if sent != nil {
		txHash = sent.TransactionHash
	}

	for i := 0; i < PollMaxTries; i++ {
		status, serr := api.CheckDatasetStatus(ctx, datasetCode)
		if serr != nil {
			return nil, serr
		}
		if status == 2 {
			return &ChainResult{TxHash: txHash, PublishStatus: 2}, nil
		}
		if status == 3 {
			return nil, fmt.Errorf("链上发布失败（publishStatus=3）")
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("上链确认已取消: %w", ctx.Err())
		case <-time.After(PollInterval):
		}
	}
	return nil, fmt.Errorf("上链确认超时（3 分钟）")
}
