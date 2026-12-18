# spec4-4 前端微信对标重构、账号资料与群聊体验完善（M4 / fim-web）

> 上游：M4；联动：spec1-1（注册/登录接口）、spec1-2（用户资料）、spec3-1/3-2/3-3（联系人与群组）、spec4-1（文件上传/头像访问）、spec2-3（聊天核心）、spec4-5/4-6（数据库基线配套）
> 版本：v1.0｜状态：已实现并实测｜更新：2026-12-18
> 依据：用户 2026-12-18 微信桌面端对标要求及三张参考截图（账号与左侧切换、联系人与群聊、输入区图标化布局）；`docs/fim架构设计.md` §5、`docs/数据库审查/00-数据库设计审查总报告.md`。指标参数均来自 `web/src/config/runtime.ts` 或服务端返回值，未写死不可推导数值。

## 1.1 功能描述与示例

本轮目标是把 fim-web 从“功能可用”提升为“结构清晰、可注册、有账号资料、与微信桌面端一致”的 IM 客户端，同时补齐群组真实可用链路。背景中性色保留 `#f5f6f8` / `#f7f7f7` / `#ffffff`，强调色采用微信绿 `#07c160`，自己消息气泡 `#95ec69`，左侧 rail `#2e2e2e`。

### 整体布局：左侧 rail + 中栏列表 + 右栏内容

| 区域 | 宽度/位置 | 职责与微信对标点 |
| --- | --- | --- |
| 左侧 rail（`AppNav.vue`） | 固定 60px 深色栏 | 顶部个人头像（点击打开资料弹窗）；聊天/通讯录/群组/聊天文件/收藏五个入口，底部设置（打开 `SettingsDialog`）；未读与好友申请角标；当前路由高亮。 |
| 中栏列表（会话列表/联系人列表/群列表） | `clamp(248px, 20.5vw, 320px)` 浅灰面板 | 顶部搜索与“+”（发起群聊）；头像、名称、时间/摘要/未读/置顶；“好友 / 新的朋友 / 搜索用户”与“我创建的群 / 我加入的群”使用横向 tabs。 |
| 右栏主内容 | 自适应 | 聊天主界面、联系人资料卡、群资料卡；无选中时显示带图标插画的空状态；聊天文件/收藏页使用 `.shell-layout.shell-2col` 两列满宽布局。 |

```text
┌──────┬──────────────────┬─────────────────────────────────────────┐
│ 头像 │ 搜索框        +  │ 会话标题          通话/视频/置顶/群管理 │
│ 聊天 │ ● 会话A   12:30  │ ─────────────────────────────────────── │
│ 通讯 │   会话B   11:02  │  [头像] 对方气泡（白）                  │
│ 群组 │                  │                  自己气泡（绿）[头像]     │
│ 设置 │                  │ ─────────────────────────────────────── │
│      │ 连接状态条       │ [表情][图片][文件][语音][视频]          │
│      │                  │ 输入区                           [发送] │
└──────┴──────────────────┴─────────────────────────────────────────┘
```

**流程**：登录/注册成功 → 进入 `/chat`（rail 默认选中聊天）→ 点击会话进入聊天；点击 rail 通讯录进入 `/contacts` 打开联系人资料卡并可直接“发消息”；点击 rail 群组进入 `/groups` 查看群资料、进入群聊或管理群；点击左上角头像打开资料弹窗修改昵称/签名/性别、上传头像或退出登录。

### 登录与注册（补齐注册）

登录页采用左品牌面板 + 右表单面板（窗口 ≤820px 隐藏品牌面板）。页签“登录 / 注册”通过 `auth-tab-login` / `auth-tab-register` 切换。

- 注册字段：账号（6–32 位 `[A-Za-z0-9_.%@-]`）、昵称（1–20 字符）、密码（8–64 位）、确认密码；前端校验失败直接展示在 `login-error`，不发起请求。
- 注册成功后使用同一 `deviceId` 自动登录并进入聊天页，会话持久化到 localStorage；重复账号显示后端错误码映射文案（如“该账号已被注册”）。
- 保留既有 E2E 契约：`login-account` / `login-password` / `login-submit` / `login-error` 与 placeholder `请输入账号` / `请输入密码`。
- 记住账号密码（`utils/loginMemory.ts`）：登录/注册成功且勾选“记住账号和密码”（默认勾选）时写入 `localStorage` 键 `fim.loginMemory`，逐项校验、损坏回退、重复账号置顶、最多 10 条；登录页显示已记住账号 chips，可一键填入或删除，下次打开自动预填最近一条。
- 多端与多账号：同账号同设备重复登录由服务端拒绝并返回 `30009 SessionAlreadyActive`，不同设备允许同时在线；本机账号列表持久化在 `fim.accounts` / `fim.activeAccount`，设置窗口可切换账号并查看/下线设备会话。

```ts
// src/stores/auth.ts（节选）
async register(account: string, password: string, nickname: string): Promise<void> {
  await authApi.register(account, password, nickname, this.deviceId);
  await this.login(account, password); // 注册后自动登录
}
```

### 账号资料与头像

- 新增通用 `UserAvatar.vue`：有头像文件时通过 `GET /api/v1/users/{id}/avatar` 换取短期签名 URL（`avatar/avatarCache.ts` 单飞 + 过期前 30 秒刷新 + 失败回退缓存），无头像时显示昵称首字；群头像带 `group` 标记使用“群”字占位且不请求用户头像接口。
- 新增 `ProfileDialog.vue`（由 `composables/profileDialog.ts` 单例状态控制）：展示账号（只读）、昵称、签名、性别、当前头像；支持本地选择图片（PNG/JPEG/WebP，≤5MB）上传为头像、保存资料后同步 `auth.setUser()` 并持久化、退出登录清空会话回 `/login`。
- 头像上传走既有 `POST /api/v1/files/upload?category=1`，再 `PUT /api/v1/users/me {avatarFileId}`；服务端以 `uploader_id == user_id && category == 1` 二次校验，防止把他人图片或非图片文件设为自己的头像。

### 会话列表与聊天布局

- 会话列表显示头像、名称（单聊昵称/账号，群聊群名，缺失时才回退“会话 {id}”）、时间、预览、未读数、置顶图标与“置顶”标签；顶部搜索按名称与预览过滤；`+` 跳转 `/groups?create=1` 自动打开建群弹窗。
- 聊天标题栏：标题 + 语音通话/视频通话/置顶/群管理图标按钮（均保留原有 `data-testid`，置顶按钮以动态 `aria-label` 表达“置顶会话/取消置顶”）；群聊标题由 `groupStore.allGroups` 按 `conversationId` 补全真实群名，页面刷新后也会补拉群列表。
- 消息区：左侧对方白色气泡 + 头像，右侧自己绿色气泡 + 头像；群聊在气泡上方显示发送者昵称（`senderMap`）；保留引用条、已读、回复、撤回、失败重发、富媒体与通话记录组件契约。服务端撤回会插入 `msgType=6` 的撤回提示消息，前端按“你/某某撤回了一条消息”居中小字展示，不再落到“暂不支持的消息类型”。
- 气泡宽度：`.message-content` 统一约束 `max-width: min(560px, 62%)`，`.message-bubble` 仅 `max-width: 100%`，避免父级收缩宽度下百分比形成循环约束，导致自己发送的短消息（如 `hi`）被压成一字一行。
- 消息列表：自己新发消息、内容高度变化或收到对方新消息时自动贴底；上滑查看历史时不强制滚底；会话切换复位；首挂默认滚到底部。
- 窄屏与缩放：`@media (max-width: 900px)` 下只有“rail + 内容”两子项页面折叠成 `56px minmax(0,1fr)`；聊天页含 `.conversation-pane` 时仍保持三列 `56px minmax(170px,220px) minmax(0,1fr)`，配合 `composables/uiScale.ts` 视口自适应缩放（0.85–1.25）及浏览器放大/缩小，消息区不折叠、不压缩。
- 聊天详情：单聊右侧为 `ChatDetailDrawer.vue`（资料卡、通话、备注、免打扰/置顶、聊天文件）；群聊右侧为独立的 `GroupDetailDrawer.vue`（群头像位于群聊名称下方，仅群主/管理员可改群名与群头像；成员搜索/网格、公告、备注、开关、清空、退出/解散），两者按 `isGroupChat` 切换、互不混用（详见 spec4-7）。
- 输入区（`Composer.vue`）：顶部工具条与微信桌面端一致，顺序为 **表情 → 文件 → 图片 → 语音 → 视频通话**，每个按钮带悬停放大、按下缩放与气泡 tooltip；表情面板为网格选择；下方为回复条、无边框 textarea、字数/错误提示与右下角图标+“发送”按钮；所有 `composer-*` testid 不变。
- 视频文件不再占用独立按钮：选择本地视频统一走“文件”入口，前端按 `file.type` 识别 `video/*` 后仍生成视频气泡（`msgType=5`），保留既有的封面 + 播放能力。

### 联系人与群组

- 联系人页三栏：左 rail + 中栏（**顶部搜索框 + “+”添加朋友 + “新的朋友”入口（带未处理申请角标）** + 好友/新的朋友/搜索用户 tabs，好友行包含头像、在线点、备注与操作按钮）+ 右栏联系人资料卡（大头像、昵称、账号、签名、在线状态、发消息/删除/拉黑）。搜索框按昵称/备注/账号即时过滤好友并给出空结果提示；“添加朋友”弹窗支持按账号或昵称搜索、展示已是好友/已申请状态、填写验证信息并发送申请。
- 群组页三栏：左 rail + 中栏（群搜索、建群按钮、我创建的群/我加入的群 tabs、群行角色标签与进入/管理按钮）+ 右栏群资料卡（群头像、群名、群号、人数、角色、公告入口、进入群聊）。保留 `group-search-input`、`group-item`、`manage-group`、`create-group*`、`apply-join-group` 等全部既有 testid；支持 `/groups?create=1` 打开建群弹窗。
- 真实环境补齐 `fim-group` systemd 服务与二进制，并把群组 RPC 端口从与 Kafka controller 冲突的 9093 调整为 9094，第三轮再因 gateway PushRPC 占用 9094 统一调整为 9097（`configs/group.yaml`、`gateway.yaml`、`conversation.yaml` 同步）。

### 视频通话：先授权、再拨号、接通前不显示画面

- 输入区“视频通话”按钮与聊天标题栏“视频通话”按钮都只做一件事：申请摄像头/麦克风权限（浏览器 `getUserMedia` 提示）并发出 `call.invite`，不再弹出本地文件选择框。
- 拨号阶段的浮层只展示对方头像呼吸环、昵称、“正在等待对方接受邀请…”与“取消”按钮；`CallOverlay` 仅在 `connected` 状态渲染 `remote-video` / `local-video`，`ChatView` 也只在 `connected` 时把 `localStream`/`remoteStream` 传入浮层，避免接通前把本地画面渲染甚至误传。
- 对方收到 `IncomingCallDialog`（含铃声）后可接听/拒绝；接听后双方进入 `connected`，显示远端画面、右下角本地小窗、静音/摄像头开关与挂断，计时从接通开始。
- 群聊或未连接实时通道时按钮置灰（`:video-call-enabled`），避免无意义拨号。

### 语音与文件：气泡与录制面板对齐微信

- 语音气泡：整条气泡可点击播放/暂停，左侧喇叭图标随播放切换为暂停，中间 12 段波形在播放时逐段起伏，右侧为时长；宽度随时长在 104–220px 自适应；未播放时显示红点。失败时提示“语音加载失败”。
- 语音录制 HUD：深色浮层 + 红点 REC + 14 段动态波形 + 实时计时（最长 60s），底部为圆形“取消/停止”；录制完成展示预览播放器与“重录/发送/取消”圆形按钮，权限失败给出可重试的中文提示。
- 文件气泡：按扩展名生成彩色类型图标（PDF/DOC/XLS/PPT/ZIP……），显示文件名、大小与下载按钮；整张卡片可点击下载（`role=button` 支持 Enter/Space），下载中按钮转为旋转 loading 与“准备中”，失败展示“文件加载失败，请重试”。

### 1.2 架构

```text
web/src
├─ api/{auth,user,...}.ts          统一 JSON 信封、错误码抛 ApiError
├─ stores/auth.ts                  登录/注册/自动登录/资料持久化
├─ avatar/avatarCache.ts           头像签名 URL 缓存（单飞、过期、失效）
├─ composables/{profileDialog,uiScale}.ts 资料弹窗开关 / 视口自适应缩放
├─ components/
│  ├─ BaseIcon.vue  UserAvatar.vue  GroupAvatar.vue  ProfileDialog.vue
│  ├─ AppNav.vue     ConversationList.vue  StatusBanner.vue
│  ├─ MessageList.vue MessageItem.vue  Composer.vue
│  ├─ settings/SettingsDialog.vue  微信式七分区设置窗口
│  ├─ chat/{ChatDetailDrawer,GroupDetailDrawer}.vue  单聊/群聊详情分离
│  └─ （媒体/通话/群管理组件保持原边界）
├─ stores/{auth,preferences,conversation,group,contact,message,connection}.ts
├─ avatar/{avatarCache,groupAvatarCache}.ts  头像签名 URL 缓存
├─ utils/loginMemory.ts  登录页记住账号密码（fim.loginMemory）
└─ views/{LoginView,ChatView,ContactsView,GroupsView,FilesView,FavoritesView}.vue
```

模块边界：API 层只做 HTTP 与类型转换；store 只维护会话/领域状态；视图通过 store 与组件 props/emits 交互；头像访问统一收口到 `avatarCache`，组件不直接拼 URL；错误统一由 `utils/error.ts` 将错误码映射为中文文案，页面只展示不重复判断协议细节。

### 1.3 接口设计

统一响应信封 `{code,message,data}`；非 0 由前端 `ApiError(code,message)` 抛出。本轮新增/依赖接口：

| 方法与路径 | 请求 | 响应 data | 错误 |
| --- | --- | --- | --- |
| `POST /api/v1/auth/register` | `{account,password,nickname}` | `{userId}` | 10001 参数非法；30001 账号已存在（错误码以 `pkg/errno` 为准） |
| `POST /api/v1/auth/login` | `{account,password,deviceId,deviceName}` + Header `X-Device-Id` | `{accessToken,refreshToken,expiresIn,user}` | 10001/10002/30002 等既有认证错误 |
| `GET /api/v1/users/{id}/avatar` | Header `Authorization` | `{fileId,url,expiresAt}`；无头像时为 `{fileId:0,url:"",expiresAt:0}` | 10001 ID 非法；30001 用户不存在；60002 文件不存在（含归属/分类校验失败）；80001 文件服务不可用 |
| `PUT /api/v1/users/me` | `{nickname?,signature?,avatarFileId?,gender?}` | 用户视图 | 既有用户资料错误 |
| `POST /api/v1/files/upload?category=1` | multipart `file` | `{fileId,name,size,mime,category,url,expiresAt}` | 既有上传错误 60001/60002/60004/90001 |

头像访问规则（`app/gateway/server/handlers_user.go: handleGetUserAvatar`）：调用方必须已认证；按路径取目标用户 → 若 `avatarFileId<=0` 直接返回空视图（不访问文件服务）→ 以**目标用户身份**调用 `file.GetFile` 做文件权限判定 → 再校验 `UploaderID == 目标用户` 且 `Category == 1`，不满足统一返回 `FileNotFound` 避免泄露文件存在性。

### 1.4 核心逻辑骨架

```ts
// 头像解析（src/avatar/avatarCache.ts）
resolveAvatarUrl(userId, force = false):
  缓存命中且未临近过期 → 返回 cached.url || null
  同一 userId 已有 in-flight 请求 → 复用 Promise
  GET /users/{userId}/avatar
    url 为空 → 缓存空结果，返回 null
    否则缓存 {url, expiresAt} 并返回 url
  请求失败 → 返回旧缓存 url 或 null（不打断页面渲染）

// 建群入口（ChatView → GroupsView）
点击会话栏“+” → router.push("/groups?create=1")
GroupsView onMounted: route.query.create === "1" → 打开 createDialog
创建成功 → 刷新我创建的群/我加入的群，资料卡展示新群
```

### 1.5 红线

- 不引入假按钮：所有 rail 图标、头像入口、工具条图标、群管理操作均连接到真实交互；禁用态明确置灰。
- 不使用明文密码/令牌落日志；记住账号密码仅在用户勾选后写入本机 `localStorage` 的 `fim.loginMemory`，不随日志或签名 URL 外泄；不把签名头像 URL 持久化到 localStorage。
- 既有 E2E 依赖的 testid、placeholder、tabs 文案与关键动作路径保持兼容；视觉样式调整不得吞掉可访问名称。
- 背景中性色与既有页面基础色保持一致，只做布局与组件细化。

### 1.6 配置与部署

| 项 | 说明 |
| --- | --- |
| 前端开发代理 | `FIM_DEV_BACKEND=http://<后端地址>:8888`，Vite 监听 `0.0.0.0:5173` |
| 本地存储键 | `fim.session` / `fim.accounts` / `fim.activeAccount` / `fim.deviceId` / `fim.loginMemory` / `fim.prefs.<userId>` |
| 真实服务 | `fim-auth`(9090)、`fim-user`(9091)、`fim-group`(**9097**)、`fim-conversation`(9095)、`fim-file`(9096)、`fim-gateway`(8888)，MinIO 9000、coturn 3478、Kafka 9092/9093；网关 `AllowOrigins` 需包含前端实际访问来源 |
| 头像文件约束 | 图片 PNG/JPEG/WebP，单文件 ≤5MB（`runtime.ts`/网关上传限制），`category=1` |
| 构建 | 仅保留 `build/` 目录；前端产物 `build/web/` |

### 1.7 验收

| 编号 | 验收点 | 测试证据 |
| --- | --- | --- |
| A-01 | 注册校验、重复账号提示、注册后自动登录并持久化 | `web/tests/unit/authProfile.spec.ts`（store 注册单测）、`web/e2e/authProfile.spec.ts`（browser mock 3 例） |
| A-02 | 资料弹窗修改昵称/签名/性别、上传头像、退出登录 | `web/e2e/authProfile.spec.ts`；真实环境 `web/e2e/realAuthGroup.spec.ts` 注册→改资料→上传头像→刷新后 `avatar-img` 可见 |
| A-03 | 头像缓存单飞、空头像与失败回退、群头像占位 | `web/tests/unit/authProfile.spec.ts`（6 例） |
| A-04 | rail/会话/聊天三栏布局、联系人资料卡、群资料卡与旧流程兼容 | `web/e2e/authProfile.spec.ts`、`web/e2e/socialFlows.spec.ts`、`web/e2e/social.spec.ts`、`web/e2e/realtime.spec.ts`、`web/e2e/richMedia.spec.ts`（mock 全套） |
| A-05 | 真实群组创建、进入群聊并双向收发 | `web/e2e/realAuthGroup.spec.ts`（真实 systemd 栈，2026-12-18 2 passed） |
| A-06 | 真实头像接口鉴权单测 | `test/unit/gateway/media_files_test.go: TestGatewayGetUserAvatar` |
| A-07 | 真实视觉与截图核验 | 1366×850 截图 `build/ui-check/01-login.png`～`10-voice-record.png`，对照用户三张微信参考图检查 rail、列表、绿色气泡、图标工具条、联系人与群资料卡；页面无 console error |
| A-08 | 通讯录顶部搜索过滤好友、空结果提示、添加朋友搜索并发送申请、新的朋友角标入口 | `web/e2e/authProfile.spec.ts: contacts search filters friends and the add-friend entry sends a real request` |
| A-09 | 输入区“视频通话”只拨号不选文件；拨号阶段无本地/远端画面；接听后才有画面 | `web/tests/unit/callOverlay.spec.ts`（3 例）、`web/tests/unit/composerMedia.spec.ts`（video-call 与 videoCallEnabled 关闭）、`web/e2e/richMedia.spec.ts`（含新增“输入区视频按钮直接发起通话”并对 filechooser 断言未触发） |
| A-10 | 语音气泡波形/播放动效/时长宽度、录制 HUD、文件卡片类型图标/整卡下载/loading | `web/tests/unit/richComponents.spec.ts`（12 例，含宽度 104/220、卡片点击下载、未知大小）、`web/tests/unit/composerMedia.spec.ts`（录制与取消） |
| A-11 | 服务端撤回提示 `msgType=6` 不再显示“暂不支持的消息类型” | `web/tests/unit/richComponents.spec.ts: renders server recall tips (msgType 6)` |
| A-12 | 登录页记住账号密码：逐项校验、损坏回退、去重置顶、10 条上限、一键填入与忘记 | `web/tests/unit/loginMemory.spec.ts`（5 例） |
| A-13 | 群聊/单聊详情分离、群头像位于群名下方且仅群主/管理员可改、同账号同设备重复登录 30009、发送后自动贴底 | `web/e2e/groupDetailAndSession.spec.ts`（4 例）、`web/tests/unit/groupDetailDrawer.spec.ts`、`chatDetailDrawer.spec.ts`、`messageList.spec.ts` |
| A-14 | 窄视口 825px 与缩放等效 660/550px 下聊天区保持三列、自己短消息 `hi` 单行显示、通讯录面板宽度正常 | `web/e2e/groupDetailAndSession.spec.ts` 窄视口与缩放回归用例 |

错误路径说明：注册页参数校验展示中文错误；接口错误经 `errorMessage(code,msg)` 映射；头像接口对无权限/非头像文件统一按 `FileNotFound` 返回；头像上传/保存失败在资料弹窗内展示 `profile-error` 且不关闭弹窗；群列表加载失败在页面显示统一错误横幅并提供重试入口；添加朋友搜索失败弹出“搜索用户失败”并保留弹窗；通话权限被拒绝时提示“请在浏览器设置中允许使用麦克风/摄像头”，环境不支持 `getUserMedia` 时统一提示“当前环境不支持音视频通话”（不向用户暴露英文 `Not supported`）；文件/语音加载失败分别提示“文件加载失败，请重试”“语音加载失败”。