# 测试策略（Testing Strategy）

本文档是 FIM 项目**测试策略的唯一事实来源**。测试目录分层见 [test/README.md](../test/README.md)。

## 维护规则

- 策略表由人工维护 `Scope`、`Level`、`Runner`、`Args` 与元数据中的非计数字段（如 `dir`）。
- 元数据中的 `files`、`tests`、`benchmarks` 为**脚本生成计数**：由 `scripts/gen_testing.py` 扫描测试树自动回写，请勿手工修改。
- 计数口径：`kind=go`（缺省）扫描 `*_test.go`，`files` 为文件数、`tests` 为 `func TestXxx(` 数、`benchmarks` 为 `func BenchmarkXxx(` 数；`kind=vitest|playwright` 扫描 `*.spec.ts`，`files` 为 spec 文件数、`tests` 为 `it(`/`test(`（含 `it.each` 顶层定义）数、`benchmarks=0`。
- 新增/调整策略行或测试后，运行 `python3 scripts/gen_testing.py` 重新生成；CI 通过 `python3 scripts/gen_testing.py --check` 校验是否已同步。
- 前端门禁由 `python scripts/ci.py all`（或 `web` 子命令）执行：`pnpm typecheck`、`pnpm test:unit`（Vitest/jsdom）、`pnpm build`、`pnpm check:budget`（对 `build/web/assets/*.{js,css}` 统计 gzip 总量并与 `runtime.ui.bundleBudgetKb` 比较，记录写入 `build/web-budget.json`）、`pnpm test:e2e`（Playwright，默认 Chromium 路由级 mock 后端 `e2e/mockBackend.ts`，覆盖双浏览器收发/已读/撤回/置顶/ACK 重发/断线补拉/kick/auth.expired/XSS/游标历史分页且上翻不强制滚底；M3 社交出口好友链路与群链路见下方 M3 章节；M4 富媒体入口（图片/文件/语音录制/引用回复）、富媒体原文下载与文件管理设置见 `web/e2e/richMedia.spec.ts`；消息操作（回复/转发/收藏/撤回）改为右键菜单展示、不常驻消息下方且支持 Esc/外部点击关闭见 `web/e2e/forwardAndLinks.spec.ts`；第三轮群详情面板与好友面板分离、同账号同设备重复登录返回 30009、发送消息后自动贴底，以及窄视口 825px 与放大后等效视口 660/550px 下聊天区保持三列、自己发送的短消息「hi」单行显示不被压成一字一行（含通讯录面板宽度回归）见 `web/e2e/groupDetailAndSession.spec.ts`）；真实后端 E2E 见 `web/e2e/realBackend.spec.ts` 与 `web/e2e/realRichMedia.spec.ts`（默认由 `FIM_E2E_REAL=1` 开关跳过）。设置 `FIM_DEV_BACKEND=http://<WSL_IP>:8888` 与 `FIM_E2E_REAL=1` 后执行 `pnpm exec playwright test e2e/realBackend.spec.ts`，会经公开 REST 注册两个唯一账号、建立单聊，并在真实网关/WS/Kafka/MySQL 上验证发送→实时送达→已读→撤回→置顶（按成员隔离）→断线重连补拉（M2 聊天链路 2026-12-18 曾实测通过，约 5.5s）；**该文件仅覆盖 M2 聊天链路，M3 好友/群聊真实后端 E2E 当前未验证**，本轮 M3 出口 E2E 为 mock 后端双浏览器流程。前端 runtime 默认值已在上述 M2 真实后端用例中验证连通性；WS 心跳、虚拟滚动阈值等容量项留在 E3 复测。
- 测试覆盖策略：依据 `docs/研究/fim需求拆解与交付对标.md` 生成基础测试用例，明确本阶段的单元测试（unit）与集成测试（integration）覆盖目标——核心模块覆盖率不低于 95%，且每个错误码路径与每条 P0/P1 需求验收点均有对应单元/集成用例，阶段验收时以覆盖率报告与需求-用例映射表为准。
- 核心模块覆盖率口径：`fim/app/...`、`fim/pkg/...`、`fim/internal/...` 全量语句覆盖率，按 **unit + 真实 MySQL integration** 合并统计（2026-12-18 最终复测：unit 单跑 86.18%，integration 53.88%，合并 **95.44% = 3122/3271 语句**，达到 ≥95% 门禁）。为保证 outbox 并发与 DLQ 恢复用例不受在线服务中继干扰，集成测试使用独立 MySQL 库（如 `fim_conversation_test`，避免与 systemd 服务共用 `fim_conversation`），并设置 `FIM_TEST_KAFKA_BROKERS` 打开真实 Kafka 用例。验证命令（WSL 内执行，MySQL 库可先 `CREATE DATABASE fim_conversation_test` 并授权给 `fim` 用户；DSN 变量从 `/etc/fim/conversation.env` 读取，勿在文档/日志中写明文密码）：
  - `GOMODCACHE=/mnt/d/go_project/gopath/pkg/mod GOPROXY=off go test -tags=unit -count=1 -covermode=atomic -coverpkg=fim/app/...,fim/pkg/...,fim/internal/... -coverprofile=build/cover_u_wsl.out ./test/unit/...`
  - `FIM_TEST_MYSQL_DSN='fim:<pw>@tcp(127.0.0.1:3306)/fim_conversation_test?charset=utf8mb4&parseTime=True&loc=Local' FIM_TEST_KAFKA_BROKERS='127.0.0.1:9092' GOMODCACHE=/mnt/d/go_project/gopath/pkg/mod GOPROXY=off go test -tags=integration -p 1 -count=1 -covermode=atomic -coverpkg=fim/app/...,fim/pkg/...,fim/internal/... -coverprofile=build/cover_int.out ./test/integration/...`
  - `python3 scripts/coverage_merge.py build/cover_u_wsl.out build/cover_int.out build/cover_merged.out && go tool cover -func=build/cover_merged.out | tail -1`
  - 2026-12-18 最终实测结果：合并覆盖率 **95.44%**（3122/3271 语句；unit 86.18% + integration 53.88%，unit 与 integration 均在同一 WSL Go 环境生成）；集成用例含真实 MySQL 8.4 的 auth/user/conversation 持久化、会话消息主链路、outbox 并发双 Relayer 去重、Kafka 全局不可用恢复后 DLQ 补投、真实 Kafka 代理 outbox 投递/消费回读（`TestOutboxRelayRealKafkaBroker` PASS 12.12s），以及 Gateway 多实例共享 Redis 在线状态与推送链路验证。

## 策略表

<!-- BEGIN:TEST_STRATEGY -->
| Scope 作用域 | Level 级别 | Runner 运行器 | Args 参数 | Metadata 元数据 |
| --- | --- | --- | --- | --- |
| auth | unit | go test | `-tags=unit -race -count=1 -shuffle=on ./test/unit/auth/...` | dir=test/unit/auth; files=13; tests=56; benchmarks=1 |
| conversation | unit | go test | `-tags=unit -race -count=1 -shuffle=on ./test/unit/conversation/...` | dir=test/unit/conversation; files=12; tests=53; benchmarks=0 |
| file | unit | go test | `-tags=unit -race -count=1 -shuffle=on ./test/unit/file/...` | dir=test/unit/file; files=1; tests=14; benchmarks=0 |
| gateway | unit | go test | `-tags=unit -race -count=1 -shuffle=on ./test/unit/gateway/...` | dir=test/unit/gateway; files=29; tests=153; benchmarks=1 |
| group | unit | go test | `-tags=unit -race -count=1 -shuffle=on ./test/unit/group/...` | dir=test/unit/group; files=5; tests=19; benchmarks=0 |
| log | unit | go test | `-tags=unit -race -count=1 -shuffle=on ./test/unit/log/...` | dir=test/unit/log; files=0; tests=0; benchmarks=0 |
| oss | unit | go test | `-tags=unit -race -count=1 -shuffle=on ./test/unit/oss/...` | dir=test/unit/oss; files=1; tests=7; benchmarks=0 |
| system | unit | go test | `-tags=unit -race -count=1 -shuffle=on ./test/unit/system/...` | dir=test/unit/system; files=5; tests=14; benchmarks=0 |
| user | unit | go test | `-tags=unit -race -count=1 -shuffle=on ./test/unit/user/...` | dir=test/unit/user; files=3; tests=16; benchmarks=0 |
| auth | integration | go test | `-tags=integration -count=1 -timeout=5m ./test/integration/auth/...` | dir=test/integration/auth; files=3; tests=12; benchmarks=0 |
| conversation | integration | go test | `-tags=integration -count=1 -timeout=5m ./test/integration/conversation/...` | dir=test/integration/conversation; files=6; tests=18; benchmarks=0 |
| file | integration | go test | `-tags=integration -count=1 -timeout=5m ./test/integration/file/...` | dir=test/integration/file; files=0; tests=0; benchmarks=0 |
| gateway | integration | go test | `-tags=integration -count=1 -timeout=5m ./test/integration/gateway/...` | dir=test/integration/gateway; files=3; tests=8; benchmarks=0 |
| group | integration | go test | `-tags=integration -count=1 -timeout=5m ./test/integration/group/...` | dir=test/integration/group; files=2; tests=5; benchmarks=0 |
| log | integration | go test | `-tags=integration -count=1 -timeout=5m ./test/integration/log/...` | dir=test/integration/log; files=0; tests=0; benchmarks=0 |
| system | integration | go test | `-tags=integration -count=1 -timeout=5m ./test/integration/system/...` | dir=test/integration/system; files=0; tests=0; benchmarks=0 |
| user | integration | go test | `-tags=integration -count=1 -timeout=5m ./test/integration/user/...` | dir=test/integration/user; files=2; tests=7; benchmarks=0 |
| cross-service | e2e | go test | `-tags=e2e -count=1 -timeout=10m ./test/e2e/...` | dir=test/e2e; files=1; tests=1; benchmarks=0 |
| cross-service | regression | go test | `-tags=regression -count=1 -timeout=10m ./test/regression/...` | dir=test/regression; files=1; tests=1; benchmarks=0 |
| web | unit | vitest | `pnpm test:unit` | kind=vitest; dir=web/tests/unit; files=28; tests=265; benchmarks=0 |
| web | e2e | playwright | `pnpm test:e2e` | kind=playwright; dir=web/e2e; files=13; tests=43; benchmarks=0 |
<!-- END:TEST_STRATEGY -->

## 错误码覆盖

- 30005～30008（CannotAddSelf、AlreadyFriends、FriendRequestNotFound、BlockedRelation）：`test/unit/user/social_test.go` 逐项覆盖好友申请、删除、拉黑与搜索路径；`test/unit/gateway/social_group_test.go` 校验网关错误码透传。
- 30009（SessionAlreadyActive，同账号同设备重复登录）：`test/unit/auth/logic_flow_test.go` 的 `TestLoginRejectsDuplicateOnSameDevice` 覆盖同设备二次登录被拒且活跃会话仅 1 条、换设备允许、登出后可重登、会话过期后可重登；`test/unit/gateway/errno_test.go` 校验码表共 39 项；前端 `web/src/utils/error.ts` 与 `web/tests/unit/error.spec.ts` 校验专属文案，E2E 在 `groupDetailAndSession.spec.ts` 校验接口返回 30009。
- 50001～50012（GroupNotFound、NotGroupMember、GroupDisbanded、GroupPermissionDenied、GroupMuteAll、MemberMuted、GroupMemberFull、OwnerCannotLeave、CannotOperateOwner、JoinRequestNotFound、NoticeLimitExceeded、NoticeNotFound）：`test/unit/group/logic_test.go` 的 `TestNoticeLimitEditDelete` 覆盖公告上限/权限/空内容/不存在/事件/删除后可发布，`test/unit/gateway/social_group_test.go` 覆盖 PUT/DELETE 路由与错误透传，`web/tests/unit/groupNoticePanel.spec.ts` 覆盖满 2 条替换/编辑/删除/只读分支；（含 `large_group_test.go` 的 201/500 成员分批边界）覆盖全部群组权限与成员状态错误路径；`test/unit/conversation/group_test.go` 校验群聊发送权限透传；`web/tests/unit/social.spec.ts`、`web/tests/unit/socialComponents.spec.ts`、`web/tests/unit/error.spec.ts` 与 `web/e2e/social.spec.ts` 覆盖前端错误映射/文案、权限菜单与主要流程。
- 50003 `GroupDisbanded`：`test/unit/conversation/message_test.go` 的 `TestSendMessageBlockedAndGroupPermissions` 断言群聊发送权限校验透传 50003 数值码；`test/unit/gateway/errno_test.go` 的 `TestErrorCodes50003And20003` 校验错误码元数据。
- 20003 `Forbidden`：`test/unit/gateway/errno_test.go` 断言数值码与包装错误保留；`test/unit/gateway/rest_test.go` 断言信封映射 HTTP 403，`test/unit/gateway/coverage_extra_test.go` 覆盖 CORS 拒绝返回 20003。
- 错误码全表：`test/unit/gateway/errno_test.go` 的 `TestAllCodesRegisteredAndRoundTrip` 校验全部注册码不重复且可往返。

## M3 社交能力测试（spec3-1 / spec3-2 / spec3-3）

- 后端单测：`test/unit/user/social_test.go`（好友申请/好友/拉黑/搜索/管理/鉴权消费/过期）、`test/unit/gateway/friend_view_test.go`（好友列表 `blockedByMe` 透传）、`test/unit/gateway/group_push_test.go`（`group.join.applied` 仅推群主/管理员且大群不回落普通成员）、`test/unit/group/logic_test.go` 与 `test/unit/group/large_group_test.go`（建群/资料/邀请/申请审批/成员/角色/禁言/公告/管理/补偿，以及 201/500 成员 `GetUsers` 分批边界）、`test/unit/conversation/group_test.go`（群会话创建与解散、群事件消费、系统消息与 outbox）、`test/unit/gateway/social_group_test.go`（好友/搜索/群组 REST 与错误透传）。
- 真实 MySQL 集成：`test/integration/group/store_integration_test.go` 验证群资料、成员、入群申请、公告与唯一约束；`test/integration/group/notice_integration_test.go` 回归编辑公告提交相同内容时 `RowsAffected=0` 不应被误判为公告不存在；`test/integration/user/store_integration_test.go` 验证用户生命周期；`test/integration/user/social_integration_test.go` 验证 `GormSocialStore` 的 pending 申请 `active_key` 唯一约束、过期清理、双向好友对与确定性行 ID、拉黑与 `ListFriends` 的 `blockedByMe`、搜索账号精确优先/昵称模糊过滤（排除自身/封禁/软删除/双向拉黑）、事务内好友申请+outbox 原子提交与回滚。集成测试读取 `FIM_TEST_MYSQL_DSN`，未设置时 SKIP；使用独立测试库（如 `fim_accept_test`）执行，不指向在线业务库。2026-12-18 在 WSL MySQL 8.4 上执行 `go test -tags=integration -race -p 1 -count=1 ./test/integration/user`，6 个用例全部 PASS；同一 DSN 下 `./test/integration/...` 的 auth/conversation/gateway/group/user 均 PASS，`TestOutboxRelayRealKafkaBroker` 因未设置 `FIM_TEST_KAFKA_BROKERS` SKIP。
- 前端组件/store 单测：`web/tests/unit/social.spec.ts` 覆盖 contact/group store 与实时事件；`web/tests/unit/socialComponents.spec.ts`（7 例）覆盖联系人“我发出的申请”展示与撤回、删除好友/拉黑二次确认、群成员 owner/admin/user 菜单可见性、踢人/退群/解散二次确认、50004/50009/50010/50008 错误文案；`web/tests/unit/error.spec.ts` 校验上述错误码映射。
- 出口 E2E（Playwright + `mockBackend.ts`，2026-12-18 执行 `pnpm exec playwright test`：14 passed，1 skipped）：`web/e2e/social.spec.ts` 覆盖联系人搜索、建群公告/申请审批及拉黑刷新后取消拉黑恢复好友；`web/e2e/socialFlows.spec.ts` 使用多个独立浏览器上下文共享同一 mock 后端，覆盖好友链路（搜索用户→发送申请→撤回→重新申请→对方同意→presence 上线/下线/再上线→单聊双向收发）与群链路（建群→邀请→搜索并申请→审批入群→禁言→踢人→成员退群→群主解散）。
- 真实后端社交 E2E：好友双浏览器完整链路（申请→同意→presence→单聊）仍未在真实栈逐项复测；本轮已在真实 systemd 栈验证“注册→资料/头像→通过 REST 建群后前端进入群聊→群消息双向送达”，见 `web/e2e/realAuthGroup.spec.ts`（设置 `FIM_E2E_REAL=1` 后可复跑）。`docs/cli.md` 已包含 `fim config check` 对 conversation/group 的支持及可复制示例。

## M4 文件服务、富媒体与通话测试（spec4-1 / spec4-2 / spec4-3）

- 后端单测：`test/unit/file/file_test.go` 覆盖上传分类大小上限（100MiB/视频 500MiB）、魔数/扩展名/MIME 白名单、OOXML/Office 保留声明 MIME、元数据重写、UUID 对象键、GetFile 权限与 `download=1` 附件签名地址（越权 60003）、DeleteFile 引用保护 20003、Cleanup/outbox relayer；`test/unit/oss/s3_test.go` 覆盖 SigV4 签名、EnsureBucket、multipart 分片阈值（5MiB）、RemoveObject、PresignGet 与 PresignDownload 的 `response-content-disposition`；`test/unit/conversation/rich_media_call_test.go` 覆盖富媒体 send 校验与 msgType 1–8 边界、`AppendCallRecord` 幂等、`CanAccessFile`/`IsFileReferenced`；`test/unit/gateway/call_test.go` 覆盖 Redis Lua 信令状态机（invite/accept/reject/candidate/hangup/timeout/busy/offline）与 sweep 超时/最大时长；`test/unit/gateway/media_files_test.go` 覆盖严格 JSON guard、分类映射、语音时长、视频 poster 校验、文件 REST 与限流 90001、`/call/ice` 凭据 HMAC 计算。
- 前端单测：`web/tests/unit/media.spec.ts` 覆盖上传校验/进度/取消、视频 500MB 上限、签名 URL 缓存过期与单次刷新、图片/视频探测、录音器（mime 选择、自动停止、取消释放轨道、权限错误文案）；`web/tests/unit/fileManager.spec.ts` 覆盖下载签名地址、目录写入、自动下载阈值、权限与目录回退、打开文件夹；`web/tests/unit/call.spec.ts` 覆盖 CallManager 呼叫/接听/拒绝/忙线/离线/超时/ICE 断连与清理；`web/tests/unit/richComponents.spec.ts` 覆盖图片灯箱、原图下载、文件原文下载、右键下载、语音已读、视频封面/播放、通话记录与引用预览；`web/tests/unit/composerMedia.spec.ts` 覆盖媒体入口、多选 20 个上限与打包提示、视频大小拦截、录音弹窗与引用取消；`web/tests/unit/components.spec.ts` 对齐 msgType=7 系统消息，并覆盖 MessageItem 右键菜单（不内联操作、右键弹出回复/转发/收藏/撤回、Esc 与外部点击关闭、他人无撤回）；`web/tests/unit/settingsDialog.spec.ts` 覆盖文件管理开关、保存位置选择与打开。
- 前端 E2E（`web/e2e/richMedia.spec.ts`，mock 后端）：覆盖富媒体发送/引用、视频通话、docx/PNG 原名原字节下载与文件管理设置；`MockBackend` 支持 multipart 原字节、UTF-8 文件名与下载参数。
- 错误码覆盖：60001/60002/60004 在前端 `utils/error.ts` 与 `media/uploader.ts` 单测及 mock 上传校验覆盖；60003 覆盖文件查询/删除越权路径；20003 覆盖删除被引用文件与富媒体文件归属校验；90001 覆盖网关上传限流；10001/10002 覆盖严格字段、msgType 6–8 直发拒绝、上传参数与大小限制；80001 覆盖 `/call/ice` 配置缺失与网络错误映射。
- 真实环境 E2E（2026-12-18 实测）：MinIO 与 coturn 部署在 D 盘并由 systemd 托管（`fim-minio`/`fim-coturn`/`fim-file`），通过 Vite 代理连接真实网关执行 `FIM_E2E_REAL=1 FIM_DEV_BACKEND=http://127.0.0.1:8888 pnpm exec playwright test e2e/realBackend.spec.ts e2e/realRichMedia.spec.ts`：M2 双浏览器用例 1 passed；`e2e/realRichMedia.spec.ts` 2 passed，覆盖真实文件服务+MinIO 的图片/文本文件/语音上传与引用回复，以及真实网关/Redis 信令/`/call/ice` 下的 1v1 视频通话与 msgType=8 通话记录落库推送。用例中 `RTCPeerConnection` 与 `MediaRecorder` 为浏览器 fake 实现（真实媒体流与公网 TURN 跨 NAT 中继 E2 未验证）；`GET /api/v1/call/ice` 返回本地 `stun/turn:127.0.0.1:3478` 及 HMAC 凭据。集成测试 `test/integration/conversation/rich_media_integration_test.go` 依赖 `FIM_TEST_MYSQL_DSN`，未设置时 SKIP。
- `golangci-lint`（version 2.16.0，WSL `/mnt/d/devtools/go/bin/golangci-lint`）已接入 `python scripts/ci.py quality`，Windows 下自动回退到 WSL 中已安装的二进制；检查项包含 gofmt/vet/build/单测与 `.golangci.yml`。

## M4 微信对标与数据库治理测试（spec4-4 / spec4-5 / spec4-6）

- 前端单测：`web/tests/unit/authProfile.spec.ts`（6 例）覆盖 auth store 注册自动登录与资料持久化、头像缓存单飞/空头像缓存回退/失效重取、`UserAvatar` 首字占位→签名 URL 渲染与群头像占位不请求接口；`web/e2e/mockBackend.ts` 增加 `/auth/register` 与 `/users/{id}/avatar`（无头像返回空视图、有头像返回 mock 签名 URL）。
- 前端 E2E（mock 后端）：`web/e2e/authProfile.spec.ts`（4 例）覆盖注册校验/重复账号/自动登录、资料弹窗改昵称签名性别、上传头像后重开弹窗显示 `<img>`、退出登录回登录页、通讯录资料卡与“发消息”回到聊天布局，以及通讯录顶部搜索过滤好友、空结果提示、“新的朋友”入口与“添加朋友”弹窗按昵称搜索并发送申请；既有 `socialFlows`/`social`/`realtime`/`richMedia` 用例同步适配图标按钮（置顶状态改用 `aria-label` 断言）后保持通过。
- 前端 E2E（真实后端）：`web/e2e/realAuthGroup.spec.ts`（设置 `FIM_E2E_REAL=1`）2 例，2026-12-18 实测 2 passed：① UI 注册新账号→自动登录 WS 已连接→修改昵称/签名→上传真实 PNG 头像→刷新后经 `GET /users/{id}/avatar`（真实 gateway+file+MinIO）显示头像；② REST 注册双账号并由真实 `fim-group` 建群，前端群列表出现真实群名（修复 ChatView/ConversationList 用 `groupStore.allGroups` 按 `conversationId` 补全标题），进入群聊后消息经真实网关/Kafka/conversation 双向送达。
- 后端单测：`test/unit/gateway/media_files_test.go: TestGatewayGetUserAvatar` 覆盖头像正常返回、上传者/分类不符统一 `FileNotFound`、无头像跳过、非法 ID、未接入错误；`test/unit/conversation/group_test.go` 增加群会话 `LastMessageAt` 非零回归断言（修复真实 MySQL 严格模式拒绝 `0000-00-00` 导致建群内部错误）。
- 数据库基线核验：`deploy/sql/00~60` 修复 outbox 尾逗号并统一五库 outbox（`idx_claim/idx_published`、`next_retry_at` 可空），新增 `log_event/operation_audit/sys_admin/sys_config/sys_announcement/stat_daily`、`file_ref_id/poster_ref_id` 生成列与索引；隔离 MySQL 8.4 验证 7 库 27 表，CI `check_sql_baseline`/`ci.py sql` 重定向临时库核对后删库。实库已应用 001～006（006 建 `message_archive` 并含归档触发/批次/冷存储方案，静态测试 `test_message_archive_plan_exists_in_baseline_and_migration`）。001 清理历史撤回正文（3→0）；002 对齐五库 outbox/会话/auth_session/索引并加 `message.uk_conv_sender_client`；003 补 `poster_ref_id`/成员尾时间索引；004 补会话过期索引；005 修 `next_retry_at` 为空（`test_outbox_next_retry_at_is_nullable_in_baselines_and_migration`）。
- 数据库治理 P0/P1 单测/集成：P0-1 SQL 基线校验；P0-2 auth outbox 中继、积压/DLQ 告警（`TestOutboxStatsAlerts`）；P0-3 最小权限账号与 setup 应用（`db_accounts.sh` 仅本库 DML，`fim_migrator` DDL，TLS 可选，受保护回归覆盖）；P0-4 撤回正文擦除（`TestRecallMessage`、`TestIntegrationReplyRecallAndRead`）；P0-5 管理面 metadata 鉴权（20001/20003）。
- P1 数据库治理：P1-2 终态 outbox 7 天分批清理（`TestOutboxRetentionCleanupBatched`）；`fim outbox replay` 仅重置失败/DLQ 且未租约行（SKIP LOCKED，清 retry/published/locked，next_retry_at=now）供中继重投（`TestCLIOutboxReplayValidation`、`TestReplayDLQRequiresDatabase`、`TestOutboxReplayDLQResetsEligibleRows`、`TestOutboxReplayCLI`）；P1-6 消息幂等键 `(conversation_id,sender_id,client_msg_id)` 与 auth 唯一活跃设备；P1-4 文件引用走生成列索引、会话列表走成员尾时间索引；P1-3 `fim reconcile` 校验并修复孤儿成员/孤儿消息/尾时间/群人数，报告文件引用失效与好友不对称（`TestAuditReportAndFix`、`TestMySQLReconcileAuditAndFix`），`fim-reconcile.timer` 每小时执行 `fim reconcile --fix --json`（`TestReconcileDeployTimerAndSchedule`）；P1-7 `pkg/dbtx` 死锁重试、并发幂等与退群移出事务（`TestRetryDeadlockThenSuccess`、`TestGormSocialConcurrentOppositeFriendPair`、`TestGroupDeleteCallsLeaverOutsideTransaction`）。
- 锁与事件顺序：已读/置顶不锁 `conversation` 行（避免大群读回执/置顶放大锁竞争），撤回统一先锁会话再锁消息避免死锁；置顶/删会话只推调用者，`conv.read`/`message.recalled` 大群事件省略 `memberIds` 由网关按会话成员回填（`TestReadAndPinAvoidConversationRowLock`、`TestRecallLocksConversationBeforeMessage`、`TestTranslatorConversationFallbackMembers`）。
- 真实环境配置：`fim-group` 二进制已构建并由 systemd 托管，zRPC 端口先由与 Kafka controller 冲突的 9093 调整为 9094，后因 9094 被 fim-gateway 的 PushRPC（GatewayRPC）占用导致 fim-group 启动冲突，群组 RPC 统一改为 9097（`configs/group.yaml` ListenOn、`configs/gateway.yaml` 与 `configs/conversation.yaml` 的 GroupRPC、`deploy/wsl/status.sh` 同步），`/etc/fim/group.yaml`、`/etc/fim/group.env` 已部署；真实前端代理 `FIM_DEV_BACKEND=http://127.0.0.1:8888` 下完成 1366×850 截图核验（`build/ui-check/01-login.png`～`09-call-waiting.png`，浏览器控制台无 error）。
- 第二轮微信对标修复（2026-12-18，同一分支）：通讯录新增顶部搜索（昵称/备注/账号即时过滤与空结果）、`+` 添加朋友弹窗（复用 `userApi.search` 与 `contact.applyFriend`，提示“已是好友/已申请”）、“新的朋友”入口与未处理角标；输入区工具条改为「表情→文件→图片→语音→视频通话」，视频按钮只触发权限申请与 `call.invite`，不再选择本地文件；`CallOverlay` 拨号态只显示头像呼吸环与“正在等待对方接受邀请…”，`connected` 后才渲染并绑定本地/远端视频，等待态仅保留“取消”；语音气泡改为可点击波形播放、录制 HUD 与文件类型卡片重做；修正服务端撤回提示 `msgType=6` 的渲染。证据：前端单测 147 passed、mock E2E 21 passed/5 skipped、真实视频信令 1 passed、`ci.py quality/web/docs` 通过。
- 文档产出：`docs/spec4-4-前端微信对标与账号资料完善.md`、`docs/spec4-5-数据库基线与核心表结构治理.md`、`docs/spec4-6-账号资料群组与审计系统表设计.md`（均为 `git add -f` 跟踪，因为 `.gitignore` 忽略 `/docs/*`）。

## M4 微信对标第三轮测试（spec4-7）

- 后端单测：`test/unit/conversation/archive_test.go` 覆盖收藏新增幂等（重复 `messageId` 返回既有记录）、非会话成员不可收藏、列表按 favoriteId 倒序游标分页、删除不存在/非本人返回 `40006 FavoriteNotFound`、`ListChatFiles` 仅返回 `msgType∈{2,3,4,5}` 且排除撤回、会话/文件名关键字过滤与 `beforeId` 分页；`test/unit/gateway/archive_test.go` 覆盖 `/chat-files`、`/favorites`（GET/POST）、`/favorites/{id}`（DELETE）参数透传、无鉴权拒绝与 RPC 错误映射；`test/unit/gateway/group_avatar_test.go` 覆盖群头像成员校验、无头像跳过文件 RPC、以上传者身份换签名 URL、`category!=1`/上传者不符统一 `60002`；`test/unit/gateway/errno_test.go` 码表 38 项含 `40006`。
- 前端单测（spec4-7）：`uiScale`、`loginMemory`、`preferences`、`groupAvatar`、`chatDetailDrawer`、`groupDetailDrawer`、`messageList`、`settingsDialog`、`archiveViews` 覆盖缩放、登录记忆、按账号偏好、群头像与群详情、消息列表贴底/加载更早、设置与聊天文件/收藏页面；`components.spec.ts` 与 `richComponents.spec.ts` 覆盖消息右键菜单触发回复/转发/收藏/撤回与状态限制。
- 前端 E2E：`web/e2e/archive.spec.ts`（mock 后端，1 例）覆盖发送文件后在聊天文件页看到按月分组行、容器宽度占满主区（>600px）、无说明句、无错误横幅、类型筛选（图片为空/文件保留）、行内预览，以及收藏一条文本消息后在收藏页查看并取消收藏回到空态；`web/e2e/mockBackend.ts` 同步补齐 `/chat-files`、`/favorites`（GET/POST/DELETE）、`/groups/{id}/avatar` 与群 `PUT avatarFileId`，消除 mock 模式下未知路由导致的「服务暂不可用，请稍后重试」兜底文案。
- 2026-12-18 实测：单测/typecheck/build/E2E（22 passed/5 skipped）通过；真实栈未复测。
- 文档产出：`docs/spec4-7-微信对标第三轮与聊天文件收藏.md`（本地不追踪，遵循 `.gitignore` 只追踪 `docs/testing.md` 与 `docs/cli.md` 的纪律）。

## M4 文件下载与文件管理修复（2026-12-19）

- 修复：OOXML/OLE 保留原 MIME，新增 `PresignDownload` 与 `GET /files/{id}?download=1` 原名下载，前端统一走 `download.ts`。
- 策略：20 个/次，文档/图/语音 100MiB、视频 500MiB，超限提示压缩；扩展 md/csv/rtf、AVIF/HEIC/TIFF 与主流视频格式；文件管理对齐微信（自动下载、只读打开、保存位置）。见单测与 E2E。

## M2 压力测试与真实后端验证

- 压测记录与参数回填：`deploy/bench/m2-stress.md`（REST 8 并发 145.19 msg/s、32 并发 55.84 msg/s；WS 握手 p95 2.555ms、ping/pong p95 0.473ms、`msg.send` ACK p50 7.884ms、推送延迟 p95 503.498ms；outbox、跨节点 PushRPC、presence 防抖/多实例、Redis 故障均有实测或集成/单测证据）。
- 压测工具：`scripts/m2_stress.py`（REST 并发发送与 outbox 状态）和 `deploy/bench/m2load/main.go`（公开 REST + WS 握手/帧/推送延迟，`go run ./deploy/bench/m2load --help` 查看参数）。
- 真实后端双浏览器 E2E：位于 `02-前端实时聊天` 分支 `web/e2e/realBackend.spec.ts`，设置 `FIM_DEV_BACKEND=http://<WSL_IP>:8888` 与 `FIM_E2E_REAL=1` 后通过 Vite 代理连真实 systemd 栈，覆盖发送→实时送达→已读→撤回→置顶（按成员隔离）→断线重连补拉；2026-12-18 实测 1 passed（约 5.5s）。
- 依赖安全扫描：`deploy/bench/security-scan.md`。`go mod verify` 通过；OSV 模块级扫描发现 `otel v1.46.0` 可达告警（修复版 v1.47.0，待用户批准升级，未擅自升级），`amqp091-go`/`goldmark` 不在主模块依赖链；`pnpm audit --registry https://registry.npmjs.org` 为 5 条 moderate 且全部位于开发/测试依赖链 `@vue/test-utils > js-beautify`，无 high/critical。`golangci-lint` 已安装并纳入 `python scripts/ci.py quality`（2026-12-18 实测 typecheck/lint/unused 通过）；`govulncheck` 仍缺失，按不擅自安装约束仅记录，需在具备工具与审批能力的环境复跑。
